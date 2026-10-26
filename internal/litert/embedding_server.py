"""OpenAI-compatible /v1/embeddings server on core LiteRT.

g0liteLLaMa runs this with the managed LiteRT-LM runtime's Python. It serves a
single-graph EmbeddingGemma .tflite with its SentencePiece tokenizer, the same
way Google's LiteRT semantic_similarity sample does: [BOS] + ids + [EOS],
padded with the pad id to the graph's fixed sequence length.
"""

import argparse
import base64
import json
import os
import threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

import numpy as np
import sentencepiece
from ai_edge_litert import hardware_accelerator
from ai_edge_litert.compiled_model import CompiledModel
from ai_edge_litert.options import CpuOptions, GpuOptions, Options

MAX_BODY_BYTES = 8 << 20
MAX_INPUTS = 256


class Embedder:
    def __init__(self, model, tokenizer, backend, threads):
        if backend == "gpu":
            # FP16 GPU math overflows in Gemma activations and returns zeros.
            options = Options(
                hardware_accelerators=hardware_accelerator.HardwareAccelerator.GPU,
                gpu_options=GpuOptions(enforce_f32=True),
            )
        else:
            options = Options(
                hardware_accelerators=hardware_accelerator.HardwareAccelerator.CPU,
                cpu_options=CpuOptions(num_threads=threads),
            )
        self.model = CompiledModel.from_file(model, options=options)
        self.tokenizer = sentencepiece.SentencePieceProcessor(model_file=tokenizer)
        signature = self.model.get_signature_by_index(0)
        details = self.model.get_input_tensor_details(signature["key"])
        self.seq_len = int(next(iter(details.values()))["shape"][-1])
        self.dims = int(np.prod(next(iter(self.model.get_output_tensor_details(signature["key"]).values()))["shape"]))
        self.lock = threading.Lock()

    def embed(self, text):
        tokenizer = self.tokenizer
        ids = [tokenizer.bos_id()] + tokenizer.encode(text)[: self.seq_len - 2] + [tokenizer.eos_id()]
        count = len(ids)
        ids += [tokenizer.pad_id()] * (self.seq_len - count)
        with self.lock:
            inputs = self.model.create_input_buffers(0)
            outputs = self.model.create_output_buffers(0)
            inputs[0].write(np.array([ids], dtype=np.int32))
            self.model.run_by_index(0, inputs, outputs)
            vector = outputs[0].read(self.dims, np.float32)
        return np.asarray(vector, dtype=np.float32), count


def make_handler(embedder, model_id):
    class Handler(BaseHTTPRequestHandler):
        def log_message(self, fmt, *args):
            pass

        def send_json(self, status, body):
            data = json.dumps(body).encode()
            self.send_response(status)
            self.send_header("Content-Type", "application/json")
            self.send_header("Content-Length", str(len(data)))
            self.end_headers()
            self.wfile.write(data)

        def error(self, status, message):
            self.send_json(status, {"error": {"message": message, "type": "invalid_request_error"}})

        def do_GET(self):
            if self.path == "/v1/models":
                self.send_json(200, {"object": "list", "data": [{"id": model_id, "object": "model", "owned_by": "g0litellama"}]})
            elif self.path == "/health":
                self.send_json(200, {"status": "ok"})
            else:
                self.error(404, "not found")

        def do_POST(self):
            if self.path != "/v1/embeddings":
                return self.error(404, "not found")
            length = int(self.headers.get("Content-Length") or 0)
            if length <= 0 or length > MAX_BODY_BYTES:
                return self.error(413 if length > MAX_BODY_BYTES else 400, "request body is empty or too large")
            try:
                request = json.loads(self.rfile.read(length))
            except ValueError:
                return self.error(400, "request body is not valid JSON")
            inputs = request.get("input") if isinstance(request, dict) else None
            if isinstance(inputs, str):
                inputs = [inputs]
            if not isinstance(inputs, list) or not inputs or not all(isinstance(item, str) and item for item in inputs):
                return self.error(400, "input must be a non-empty string or a non-empty list of non-empty strings")
            if len(inputs) > MAX_INPUTS:
                return self.error(400, f"input accepts at most {MAX_INPUTS} strings")
            dimensions = request.get("dimensions", embedder.dims)
            if not isinstance(dimensions, int) or isinstance(dimensions, bool) or not 1 <= dimensions <= embedder.dims:
                return self.error(400, f"dimensions must be an integer from 1 to {embedder.dims}")
            encoding = request.get("encoding_format", "float")
            if encoding not in ("float", "base64"):
                return self.error(400, "encoding_format must be float or base64")
            data, tokens = [], 0
            for index, text in enumerate(inputs):
                vector, count = embedder.embed(text)
                tokens += count
                if dimensions < embedder.dims:
                    # Matryoshka truncation keeps a normalized prefix.
                    vector = vector[:dimensions]
                    vector = vector / max(float(np.linalg.norm(vector)), 1e-12)
                value = base64.b64encode(vector.astype("<f4").tobytes()).decode() if encoding == "base64" else vector.tolist()
                data.append({"object": "embedding", "index": index, "embedding": value})
            self.send_json(200, {"object": "list", "model": model_id, "data": data, "usage": {"prompt_tokens": tokens, "total_tokens": tokens}})

    return Handler


def main():
    parser = argparse.ArgumentParser()
    parser.add_argument("--host", required=True)
    parser.add_argument("--port", type=int, required=True)
    parser.add_argument("--model", required=True)
    parser.add_argument("--tokenizer", required=True)
    parser.add_argument("--model-id", required=True)
    parser.add_argument("--backend", choices=("cpu", "gpu"), required=True)
    parser.add_argument("--threads", type=int, default=min(os.cpu_count() or 1, 8))
    args = parser.parse_args()
    embedder = Embedder(args.model, args.tokenizer, args.backend, args.threads)
    server = ThreadingHTTPServer((args.host, args.port), make_handler(embedder, args.model_id))
    print(f"LiteRT embedding server for {args.model_id} on {args.host}:{args.port} ({args.backend}, seq {embedder.seq_len})", flush=True)
    server.serve_forever()


if __name__ == "__main__":
    main()
