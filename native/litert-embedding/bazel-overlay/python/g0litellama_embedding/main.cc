#include <cmath>
#include <iostream>
#include <memory>
#include <optional>
#include <string>
#include <utility>
#include <vector>

#include "absl/base/log_severity.h"
#include "absl/flags/flag.h"
#include "absl/flags/parse.h"
#include "absl/log/globals.h"
#include "absl/status/status.h"
#include "absl/status/statusor.h"
#include "litert/cc/internal/scoped_file.h"
#include "litert/cc/litert_environment.h"
#include "nlohmann/json.hpp"
#include "runtime/components/model_resources.h"
#include "runtime/components/model_resources_litert_lm.h"
#include "runtime/core/embedding_engine_impl.h"
#include "runtime/engine/embedding_engine.h"
#include "runtime/engine/embedding_engine_settings.h"
#include "runtime/engine/io_types.h"
#include "runtime/executor/executor_settings_base.h"
#include "runtime/util/litert_lm_loader.h"
#include "runtime/util/status_macros.h"
#include "runtime/util/litert_util.h"
#include "support/tokenizer/tokenizer.h"

ABSL_FLAG(std::string, backend, "cpu", "Embedding executor backend.");
ABSL_FLAG(std::string, model_path, "", "Compatible .litertlm embedding bundle.");

namespace {

using ::litert::lm::Backend;
using ::litert::lm::EmbeddingEngine;
using ::litert::lm::EmbeddingEngineImpl;
using ::litert::lm::EmbeddingEngineSettings;
using ::litert::lm::InputData;
using ::litert::lm::InputText;
using ::litert::lm::LitertLmLoader;
using ::litert::lm::ModelAssets;
using ::litert::lm::ModelResourcesLitertLm;
using ::litert::lm::ModelType;
using ::litert::lm::OwnedEnvironment;
using Json = nlohmann::json;

constexpr size_t kMaxRequestBytes = 1 << 20;
constexpr size_t kMaxInputCount = 128;
constexpr size_t kMaxInputBytes = 32 << 10;
constexpr size_t kMaxAggregateInputBytes = 512 << 10;
constexpr size_t kMaxVectorCount = 128;
constexpr size_t kMaxVectorDimension = 8192;
constexpr size_t kMaxResponseBytes = 16 << 20;

struct LoadedEngine {
  std::unique_ptr<EmbeddingEngine> engine;
  ::litert::support::Tokenizer* tokenizer;
};

absl::StatusOr<LoadedEngine> LoadEngine() {
  const std::string model_path = absl::GetFlag(FLAGS_model_path);
  if (model_path.empty()) {
    return absl::InvalidArgumentError("model path is empty");
  }
  LITERT_ASSIGN_OR_RETURN(auto scoped_file,
                          ::litert::ScopedFile::Open(model_path));
  LITERT_ASSIGN_OR_RETURN(auto loader,
                          LitertLmLoader::Create(std::move(scoped_file)));
  LITERT_ASSIGN_OR_RETURN(
      auto resources, ModelResourcesLitertLm::Create(std::move(loader)));
  if (!resources->GetTFLiteModel(ModelType::kTfLiteEmbedder).ok() ||
      !resources->GetTFLiteModel(ModelType::kTfLiteTextEncoder).ok()) {
    return absl::FailedPreconditionError(
        "embedding bundle requires TF_LITE_EMBEDDER and TF_LITE_TEXT_ENCODER graphs");
  }
  LITERT_ASSIGN_OR_RETURN(auto tokenizer, resources->GetTokenizer());
  if (tokenizer == nullptr) {
    return absl::NotFoundError("tokenizer not found in model resources");
  }
  LITERT_ASSIGN_OR_RETURN(auto environment,
                          ::litert::Environment::Create({}));
  auto owned_environment = std::make_unique<OwnedEnvironment>(OwnedEnvironment{
      /*magic_number_configs_helper=*/nullptr, std::move(environment)});
  LITERT_ASSIGN_OR_RETURN(
      Backend backend,
      ::litert::lm::GetBackendFromString(absl::GetFlag(FLAGS_backend)));
  LITERT_ASSIGN_OR_RETURN(auto assets, ModelAssets::Create(model_path));
  LITERT_ASSIGN_OR_RETURN(
      auto settings, EmbeddingEngineSettings::CreateDefault(
                         assets, backend, std::nullopt, std::nullopt));
  auto* tokenizer_pointer = tokenizer.get();
  LITERT_ASSIGN_OR_RETURN(
      auto engine,
      EmbeddingEngineImpl::Create(std::move(resources),
                                  std::move(owned_environment),
                                  std::move(tokenizer), std::move(settings)));
  return LoadedEngine{std::move(engine), tokenizer_pointer};
}

Json Error(const std::string& id, const std::string& type,
           const std::string& message) {
  return {{"id", id}, {"error", {{"type", type}, {"message", message}}}};
}

Json Embed(LoadedEngine& loaded, const Json& request) {
  const std::string id = request.value("id", "");
  if (id.empty() || !request.contains("inputs") ||
      !request["inputs"].is_array() || request["inputs"].empty()) {
    return Error(id, "invalid_request_error", "id and non-empty inputs are required");
  }
  if (request["inputs"].size() > kMaxInputCount) {
    return Error(id, "invalid_request_error", "input count exceeds 128");
  }
  std::vector<std::vector<InputData>> batch;
  int prompt_tokens = 0;
  size_t input_bytes = 0;
  for (const auto& value : request["inputs"]) {
    if (!value.is_string() || value.get_ref<const std::string&>().empty()) {
      return Error(id, "invalid_request_error", "inputs must contain non-empty strings");
    }
    const std::string input = value.get<std::string>();
    if (input.size() > kMaxInputBytes) {
      return Error(id, "invalid_request_error", "one input exceeds 32768 bytes");
    }
    input_bytes += input.size();
    if (input_bytes > kMaxAggregateInputBytes) {
      return Error(id, "invalid_request_error", "aggregate input exceeds 524288 bytes");
    }
    auto tokens = loaded.tokenizer->TextToTokenIds(input);
    if (!tokens.ok()) return Error(id, "tokenizer_error", tokens.status().ToString());
    prompt_tokens += tokens->size();
    batch.emplace_back();
    batch.back().emplace_back(InputText(input));
  }
  auto result = loaded.engine->ComputeEmbeddingBatch(
      batch, {.normalize = request.value("normalize", true)});
  if (!result.ok()) return Error(id, "engine_error", result.status().ToString());
  if (result->size() > kMaxVectorCount) {
    return Error(id, "invalid_engine_output", "vector count exceeds 128");
  }
  Json vectors = Json::array();
  size_t dimension = 0;
  for (const auto& response : *result) {
    if (response.embedding.empty()) {
      return Error(id, "invalid_engine_output", "embedding vector is empty");
    }
    if (response.embedding.size() > kMaxVectorDimension) {
      return Error(id, "invalid_engine_output", "embedding dimension exceeds 8192");
    }
    if (dimension == 0) dimension = response.embedding.size();
    if (response.embedding.size() != dimension) {
      return Error(id, "invalid_engine_output", "embedding dimensions differ");
    }
    for (float value : response.embedding) {
      if (!std::isfinite(value)) {
        return Error(id, "invalid_engine_output", "embedding value is not finite");
      }
    }
    vectors.push_back(response.embedding);
  }
  if (vectors.size() != batch.size()) {
    return Error(id, "invalid_engine_output", "embedding count differs from input count");
  }
  return {{"id", id},
          {"embeddings", std::move(vectors)},
          {"usage", {{"prompt_tokens", prompt_tokens}}}};
}

}  // namespace

int main(int argc, char** argv) {
  absl::ParseCommandLine(argc, argv);
  absl::SetMinLogLevel(absl::LogSeverityAtLeast::kError);
  absl::SetStderrThreshold(absl::LogSeverityAtLeast::kError);
  auto loaded = LoadEngine();
  if (!loaded.ok()) {
    std::cout << Json{{"ready", false},
                      {"error", {{"type", "initialization_error"},
                                 {"message", loaded.status().ToString()}}}}
                     .dump()
              << std::endl;
    return 1;
  }
  std::cout << Json{{"ready", true}}.dump() << std::endl;
  while (true) {
    std::string line;
    line.reserve(kMaxRequestBytes);
    bool saw_input = false;
    bool oversized = false;
    for (char value; std::cin.get(value);) {
      saw_input = true;
      if (value == '\n') break;
      if (line.size() < kMaxRequestBytes) {
        line.push_back(value);
      } else {
        oversized = true;
      }
    }
    if (!saw_input && !std::cin) break;
    if (oversized) {
      std::cout << Error("", "invalid_request_error",
                         "request exceeds 1048576 bytes")
                       .dump()
                << std::endl;
      continue;
    }
    try {
      Json request = Json::parse(line);
      std::string response = Embed(*loaded, request).dump();
      if (response.size() > kMaxResponseBytes) {
        response = Error(request.value("id", ""), "invalid_engine_output",
                         "response exceeds 16777216 bytes")
                       .dump();
      }
      std::cout << response << std::endl;
    } catch (const std::exception& error) {
      std::cout << Error("", "invalid_request_error", error.what()).dump()
                << std::endl;
    }
  }
  return 0;
}
