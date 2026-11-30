// Package serviceconfig reads and updates the headless service definition.
package serviceconfig

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/json/jsontext"
	jsonv2 "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"g0litellama/internal/accesspolicy"
	"g0litellama/internal/platform"
	"g0litellama/internal/runnerbackend"
	"g0litellama/internal/supervisor"
)

const maxFileBytes = 4 << 20

var (
	strictJSON = jsonv2.WithUnmarshalers(jsonv2.UnmarshalFunc(func(data []byte, value *string) error {
		if len(data) == 0 || data[0] != '"' {
			return errors.New("expected a string")
		}
		return json.Unmarshal(data, value)
	}))
	ErrNotFound = errors.New("runner is not declared in the service file")
	ErrConflict = errors.New("service file conflict")
	ErrInvalid  = errors.New("invalid service definition")

	runnerID = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,95}$`)
	envName  = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_]*$`)
)

type Runner struct {
	ID            string                     `json:"id"`
	Role          supervisor.Role            `json:"role"`
	Runtime       supervisor.Runtime         `json:"runtime"`
	Backend       supervisor.Backend         `json:"backend"`
	Device        string                     `json:"device,omitempty"`
	ModelID       string                     `json:"modelId,omitempty"`
	ModelPath     string                     `json:"modelPath,omitempty"`
	Executable    string                     `json:"executable,omitempty"`
	Variant       string                     `json:"variant,omitempty"`
	Tokenizer     string                     `json:"tokenizer,omitempty"`
	Projector     string                     `json:"projector,omitempty"`
	Port          int                        `json:"port"`
	Autostart     bool                       `json:"autostart,omitempty"`
	RestartPolicy supervisor.RestartPolicy   `json:"restartPolicy,omitempty"`
	Args          []string                   `json:"args,omitzero"`
	Env           map[string]string          `json:"env,omitempty"`
	LiteRT        *supervisor.LiteRTSettings `json:"litert,omitempty"`
}

type Listener struct {
	Address          string   `json:"address"`
	AllowedClients   []string `json:"allowedClients"`
	TrustedOperators []string `json:"trustedOperators,omitempty"`
}

type Config struct {
	Listen   Listener                   `json:"listen"`
	Runners  []Runner                   `json:"runners"`
	Routes   map[supervisor.Role]string `json:"routes,omitempty"`
	Settings json.RawMessage            `json:"settings,omitempty"`
	Policy   *accesspolicy.Policy       `json:"-"`
}

type File struct {
	Path    string
	Config  Config
	editKey [32]byte
}

func Open(path string) (File, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return File{}, err
	}
	path, err = filepath.EvalSymlinks(absolute)
	if err != nil {
		return File{}, err
	}
	data, _, err := readFile(path)
	if err != nil {
		return File{}, err
	}
	config, err := parse(data)
	file := File{Path: path, Config: config}
	if err == nil {
		_, err = rand.Read(file.editKey[:])
	}
	return file, err
}

func parse(data []byte) (Config, error) {
	var config Config
	if err := jsonv2.Unmarshal(data, &config, jsonv2.RejectUnknownMembers(true), strictJSON); err != nil {
		return Config{}, invalidJSON(err)
	}
	host, port, err := net.SplitHostPort(config.Listen.Address)
	if err != nil {
		return Config{}, fmt.Errorf("%w: listen.address must contain a numeric IP address and port", ErrInvalid)
	}
	address, err := netip.ParseAddr(host)
	if err != nil || address.Zone() != "" {
		return Config{}, fmt.Errorf("%w: listen.address must use a numeric IP address without a zone", ErrInvalid)
	}
	listenerPort, err := strconv.Atoi(port)
	if err != nil || listenerPort < 1 || listenerPort > 65535 {
		return Config{}, fmt.Errorf("%w: listen.address port must be between 1 and 65535", ErrInvalid)
	}
	config.Policy, err = accesspolicy.Parse(config.Listen.AllowedClients, config.Listen.TrustedOperators)
	if err != nil {
		return Config{}, fmt.Errorf("%w: listen.%w", ErrInvalid, err)
	}
	if config.Runners == nil {
		return Config{}, fmt.Errorf("%w: runners must be an array (use [] for no runners)", ErrInvalid)
	}
	ids := make(map[string]supervisor.Role, len(config.Runners))
	ports := make(map[int]string, len(config.Runners))
	for index, runner := range config.Runners {
		field := func(name, message string) (Config, error) {
			return Config{}, fmt.Errorf("%w: runners[%d].%s %s", ErrInvalid, index, name, message)
		}
		if !runnerID.MatchString(runner.ID) {
			return field("id", "must be 1 to 96 letters, digits, dots, underscores, or hyphens and start with a letter or digit")
		}
		if _, exists := ids[runner.ID]; exists {
			return field("id", "duplicates another runner ID")
		}
		if !validRole(runner.Role) {
			return field("role", "must be main, embedding, reranking, or decision")
		}
		ids[runner.ID] = runner.Role
		if runner.Runtime != supervisor.RuntimeLlamaCPP && runner.Runtime != supervisor.RuntimeLiteRT {
			return field("runtime", "must be llamacpp or litert")
		}
		if runner.Role == supervisor.RoleDecision && runner.Runtime != supervisor.RuntimeLlamaCPP {
			return field("runtime", "must be llamacpp for decision runners")
		}
		if !runnerbackend.Valid(runner.Backend) {
			return field("backend", "must identify a supported backend")
		}
		if !runnerbackend.ValidDevice(runner.Backend, runner.Device) {
			return field("device", "is invalid for this backend")
		}
		if runner.RestartPolicy != "" && runner.RestartPolicy != supervisor.RestartNever && runner.RestartPolicy != supervisor.RestartOnFailure {
			return field("restartPolicy", "must be never or on-failure")
		}
		if runner.Port < 1 || runner.Port > 65535 {
			return field("port", "must be between 1 and 65535")
		}
		if runner.Port == listenerPort && platform.TCPHostsOverlap(host, "127.0.0.1") {
			return field("port", "conflicts with listen.address")
		}
		if previous, exists := ports[runner.Port]; exists {
			return field("port", fmt.Sprintf("conflicts with runner %q", previous))
		}
		ports[runner.Port] = runner.ID
		if runner.ModelID == "" && runner.ModelPath == "" {
			return field("modelId", "is required when modelPath is omitted")
		}
		if runner.Variant != "" && (!runnerID.MatchString(runner.Variant) || runner.Executable != "" || runner.Runtime != supervisor.RuntimeLlamaCPP) {
			return field("variant", "must name an installed llama.cpp variant and cannot be combined with executable")
		}
		for _, path := range []struct{ field, value string }{
			{"modelPath", runner.ModelPath}, {"modelId", runner.ModelID},
			{"executable", runner.Executable}, {"projector", runner.Projector}, {"tokenizer", runner.Tokenizer},
		} {
			if strings.ContainsRune(path.value, 0) {
				return field(path.field, "contains a NUL byte")
			}
		}
		if runner.Tokenizer != "" && (runner.Runtime != supervisor.RuntimeLiteRT || runner.Role != supervisor.RoleEmbedding) {
			return field("tokenizer", "can only be set for a legacy LiteRT embedding graph")
		}
		if runner.Runtime == supervisor.RuntimeLiteRT && (runner.Projector != "" || runner.Args != nil) {
			return field("args or projector", "can only be set for llama.cpp")
		}
		if runner.LiteRT != nil && (runner.Runtime != supervisor.RuntimeLiteRT || runner.LiteRT.ConfigPath != "") {
			return field("litert", "can only configure LiteRT settings; configPath is managed by the core")
		}
		for argIndex, argument := range runner.Args {
			if strings.ContainsRune(argument, 0) {
				return field(fmt.Sprintf("args[%d]", argIndex), "contains a NUL byte")
			}
			option, _, _ := strings.Cut(argument, "=")
			if option == "--no-mmproj" && runner.Projector != "" {
				return field("projector", "cannot be combined with --no-mmproj")
			}
			switch option {
			case "-m", "--model", "--model-url", "--hf-repo", "-hf", "--hf-file", "-hff", "--alias", "--host", "--port", "--mmproj", "--mmproj-url":
				return field(fmt.Sprintf("args[%d]", argIndex), "duplicates a model, projector, alias, or listener field managed by the core")
			}
		}
		envKeys := make(map[string]bool, len(runner.Env))
		for key, value := range runner.Env {
			folded := strings.ToUpper(key)
			if !envName.MatchString(key) || strings.ContainsRune(value, 0) || envKeys[folded] {
				return field("env", "must use unique environment names and values without NUL bytes")
			}
			envKeys[folded] = true
		}
	}
	for role, id := range config.Routes {
		if !validRole(role) {
			return Config{}, fmt.Errorf("%w: routes keys must be main, embedding, reranking, or decision", ErrInvalid)
		}
		if ids[id] != role {
			return Config{}, fmt.Errorf("%w: routes.%s must name a declared %s runner", ErrInvalid, role, role)
		}
	}
	return config, nil
}

func validRole(role supervisor.Role) bool {
	return role == supervisor.RoleMain || role == supervisor.RoleEmbedding || role == supervisor.RoleReranking || role == supervisor.RoleDecision
}

func invalidJSON(err error) error {
	var semantic *jsonv2.SemanticError
	if errors.As(err, &semantic) {
		return fmt.Errorf("%w: %s has an unknown field or invalid value type at byte %d", ErrInvalid, semantic.JSONPointer, semantic.ByteOffset)
	}
	var syntax *jsontext.SyntacticError
	if errors.As(err, &syntax) {
		return fmt.Errorf("%w: malformed JSON at byte %d", ErrInvalid, syntax.ByteOffset)
	}
	return fmt.Errorf("%w: expected one JSON object", ErrInvalid)
}

func readFile(path string) ([]byte, os.FileMode, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, errors.New("service configuration must be a regular file")
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer file.Close()
	info, err = file.Stat()
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() {
		return nil, 0, errors.New("service configuration must be a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxFileBytes+1))
	if len(data) > maxFileBytes {
		return nil, 0, fmt.Errorf("service configuration exceeds %d bytes", maxFileBytes)
	}
	return data, info.Mode(), err
}

func (f File) revision(id string, data []byte) string {
	sum := sha256.Sum256(data)
	mac := hmac.New(sha256.New, f.editKey[:])
	_, _ = mac.Write(sum[:])
	_, _ = mac.Write([]byte(id))
	return hex.EncodeToString(mac.Sum(nil))
}

// ReadRunner returns the actual on-disk definition and its file revision.
func (f File) ReadRunner(id string) (json.RawMessage, string, error) {
	data, _, err := readFile(f.Path)
	if err != nil {
		return nil, "", err
	}
	start, end, err := runnerSpan(data, id)
	if err != nil {
		return nil, "", err
	}
	return data[start:end], f.revision(id, data), nil
}

// PrepareRunner validates a replacement and returns the write to perform once
// the supervisor has reserved the runner for editing.
func (f File) PrepareRunner(id, expected string, entry json.RawMessage) (Config, Runner, func() error, error) {
	data, mode, err := readFile(f.Path)
	if err != nil {
		return Config{}, Runner{}, nil, err
	}
	if expected != f.revision(id, data) {
		return Config{}, Runner{}, nil, ErrConflict
	}
	start, end, err := runnerSpan(data, id)
	if err != nil {
		return Config{}, Runner{}, nil, err
	}
	var runner Runner
	if err := jsonv2.Unmarshal(entry, &runner, jsonv2.RejectUnknownMembers(true), strictJSON); err != nil {
		return Config{}, Runner{}, nil, invalidJSON(err)
	}
	if runner.ID != id {
		return Config{}, Runner{}, nil, fmt.Errorf("%w: id must match the runner being edited", ErrInvalid)
	}
	var formatted bytes.Buffer
	prefix := ""
	lineStart := bytes.LastIndexByte(data[:start], '\n') + 1
	if line := data[lineStart:start]; len(bytes.TrimSpace(line)) == 0 {
		prefix = string(line)
	}
	if err := json.Indent(&formatted, bytes.TrimSpace(entry), prefix, "  "); err != nil {
		return Config{}, Runner{}, nil, invalidJSON(err)
	}
	replacement := append(append(append([]byte(nil), data[:start]...), formatted.Bytes()...), data[end:]...)
	config, err := parse(replacement)
	if err != nil {
		return Config{}, Runner{}, nil, err
	}
	if len(replacement) > maxFileBytes {
		return Config{}, Runner{}, nil, fmt.Errorf("%w: replacement exceeds %d bytes", ErrInvalid, maxFileBytes)
	}
	return config, runner, func() error {
		return writeFile(f.Path, data, replacement, mode)
	}, nil
}

func runnerSpan(data []byte, id string) (int, int, error) {
	if _, err := parse(data); err != nil {
		return 0, 0, err
	}
	decoder := jsontext.NewDecoder(bytes.NewReader(data))
	_, _ = decoder.ReadToken()
	for decoder.PeekKind() == '"' {
		key, _ := decoder.ReadToken()
		if key.String() != "runners" {
			_ = decoder.SkipValue()
			continue
		}
		_, _ = decoder.ReadToken()
		for decoder.PeekKind() == '{' {
			value, _ := decoder.ReadValue()
			var runner struct {
				ID string `json:"id"`
			}
			_ = json.Unmarshal(value, &runner)
			end := int(decoder.InputOffset())
			if runner.ID == id {
				return end - len(value), end, nil
			}
		}
		break
	}
	return 0, 0, ErrNotFound
}
