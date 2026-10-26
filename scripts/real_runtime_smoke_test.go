package scripts

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"g0litellama/internal/runtimeinstaller"
)

func TestMissingWSLDistroOutputIsSkippable(t *testing.T) {
	output := []byte(`Windows Subsystem for Linux has no installed distributions.
You can resolve this by installing a distribution with the instructions below:
`)
	if !missingWSLDistroOutput(output) {
		t.Fatal("missing WSL distro output was not recognized")
	}
}

func TestWindowsBashProbeFailureWithoutCapturedOutputIsSkippable(t *testing.T) {
	if reason := windowsBashSkipReason(errors.New("exit status 1"), nil); reason == "" {
		t.Fatal("Windows bash probe failure should be skippable even without captured output")
	}
}

func TestRealRuntimeSmokeCoversTextAndMultimodal(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("real-runtime-smoke.sh requires Unix process groups; Windows uses native lifecycle coverage")
	}

	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is required to run real-runtime-smoke.sh")
	}
	if _, err := exec.LookPath("bun"); err != nil {
		t.Skip("bun is required by real-runtime-smoke.sh and the fake runtime")
	}

	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve g0liteLLaMa root: %v", err)
	}

	tmp := t.TempDir()
	appRoot := filepath.Join(tmp, "app")
	managedRuntime := installManagedLiteRTSmokeFixture(t, root, appRoot)
	modelFile := filepath.Join(tmp, "gemma-4-E2B-it.litertlm")
	if err := os.WriteFile(modelFile, []byte("fake model"), 0o644); err != nil {
		t.Fatalf("write fake model: %v", err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()

	cmd := exec.CommandContext(ctx, bash, filepath.Join(root, "scripts", "real-runtime-smoke.sh"))
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"LITERT_LM_BIN="+managedRuntime.Executable,
		"LITERT_HOME="+filepath.Join(tmp, "litert-home"),
		"G0LITELLAMA_HOME="+appRoot,
		"MODEL_FILE="+modelFile,
		"READY_TIMEOUT_SECONDS=20",
		"CHAT_TIMEOUT_SECONDS=20",
	)

	output, err := cmd.CombinedOutput()
	if ctx.Err() != nil {
		t.Fatalf("real-runtime-smoke.sh timed out:\n%s", output)
	}
	if err != nil {
		t.Fatalf("real-runtime-smoke.sh failed: %v\n%s", err, output)
	}

	text := string(output)
	if !strings.Contains(text, "Assistant: OK.") {
		t.Fatalf("text chat smoke output missing assistant response:\n%s", text)
	}
	if !strings.Contains(text, "Multimodal assistant: fake multimodal response") {
		t.Fatalf("multimodal smoke output missing assistant response:\n%s", text)
	}
	if !strings.Contains(text, "Managed backend probe completed: litert/cpu") || !strings.Contains(text, "Multimodal capability: unknown (text-only probe)") {
		t.Fatalf("smoke output missing probe-backed capability evidence:\n%s", text)
	}
}

func TestRealRuntimeSmokeCleansUpAfterReadinessTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signal and process cleanup assertion is unix-specific")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is required")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve root: %v", err)
	}
	appPort, runtimePort := smokePorts(t)
	sentinel := exec.Command("sleep", "30")
	if err := sentinel.Start(); err != nil {
		t.Fatalf("start sentinel: %v", err)
	}
	t.Cleanup(func() {
		_ = sentinel.Process.Kill()
		_ = sentinel.Wait()
	})

	output, err := newRealRuntimeSmokeCommand(t, bash, root, "hang", appPort, runtimePort, "1").CombinedOutput()
	if err == nil {
		t.Fatalf("readiness timeout smoke unexpectedly passed:\n%s", output)
	}
	if !strings.Contains(string(output), "did not become available") {
		t.Fatalf("timeout output missing readiness failure:\n%s", output)
	}
	assertSmokePortsReleased(t, appPort, runtimePort)
	if err := sentinel.Process.Signal(syscall.Signal(0)); err != nil {
		t.Fatalf("cleanup killed unrelated sentinel: %v", err)
	}
}

func TestRealRuntimeSmokeCleansUpAfterInterrupt(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("signal and process cleanup assertion is unix-specific")
	}
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash is required")
	}
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve root: %v", err)
	}
	appPort, runtimePort := smokePorts(t)
	cmd := newRealRuntimeSmokeCommand(t, bash, root, "", appPort, runtimePort, "20")
	var output bytes.Buffer
	cmd.Stdout = &output
	cmd.Stderr = &output
	if err := cmd.Start(); err != nil {
		t.Fatalf("start smoke script: %v", err)
	}
	if !waitForSmokePort(appPort, 25*time.Second) {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		t.Fatalf("smoke app did not start before interrupt:\n%s", output.String())
	}
	if err := cmd.Process.Signal(os.Interrupt); err != nil {
		t.Fatalf("interrupt smoke script: %v", err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatalf("interrupted smoke unexpectedly passed:\n%s", output.String())
	}
	assertSmokePortsReleased(t, appPort, runtimePort)
}

func newRealRuntimeSmokeCommand(t *testing.T, bash, root, mode string, appPort, runtimePort int, readyTimeout string) *exec.Cmd {
	t.Helper()
	tmp := t.TempDir()
	fakeRuntime := filepath.Join(tmp, "litert-lm")
	if err := os.WriteFile(fakeRuntime, []byte(fakeLiteRTLM("fake")), 0o755); err != nil {
		t.Fatalf("write fake runtime: %v", err)
	}
	modelFile := filepath.Join(tmp, "gemma-4-E2B-it.litertlm")
	if err := os.WriteFile(modelFile, []byte("fake model"), 0o644); err != nil {
		t.Fatalf("write fake model: %v", err)
	}
	cmd := exec.Command(bash, filepath.Join(root, "scripts", "real-runtime-smoke.sh"))
	cmd.Dir = root
	cmd.Env = append(os.Environ(),
		"LITERT_LM_BIN="+fakeRuntime,
		"LITERT_HOME="+filepath.Join(tmp, "litert-home"),
		"MODEL_FILE="+modelFile,
		"READY_TIMEOUT_SECONDS="+readyTimeout,
		"CHAT_TIMEOUT_SECONDS=20",
		"G0LITELLAMA_PORT="+strconv.Itoa(appPort),
		"RUNTIME_PORT="+strconv.Itoa(runtimePort),
		"FAKE_LITERT_MODE="+mode,
	)
	return cmd
}

func installManagedLiteRTSmokeFixture(t *testing.T, root, appRoot string) runtimeinstaller.ManagedLiteRT {
	t.Helper()
	contractData, err := os.ReadFile(filepath.Join(root, "internal", "runtimeinstaller", "litert-integrity.json"))
	if err != nil {
		t.Fatalf("read LiteRT compatibility contract: %v", err)
	}
	var contract struct {
		SchemaVersion  int    `json:"schemaVersion"`
		PackageVersion string `json:"packageVersion"`
		UpstreamCommit string `json:"upstreamCommit"`
		Modules        []struct {
			SourcePath          string `json:"sourcePath"`
			InstalledModulePath string `json:"installedModulePath"`
		} `json:"modules"`
	}
	if err := json.Unmarshal(contractData, &contract); err != nil {
		t.Fatalf("parse LiteRT compatibility contract: %v", err)
	}
	sources, err := decodeLiteRTSourceFixtures()
	if err != nil {
		t.Fatalf("decode official LiteRT source fixtures: %v", err)
	}

	installer := runtimeinstaller.New(runtimeinstaller.Config{
		Root: appRoot,
		LookupPath: func(name string) (string, error) {
			if name != "uv" {
				return "", exec.ErrNotFound
			}
			return name, nil
		},
		RunCommand: func(_ context.Context, _ string, _ []string, env []string) error {
			toolDir, binDir := envValue(env, "UV_TOOL_DIR"), envValue(env, "UV_TOOL_BIN_DIR")
			if toolDir == "" || binDir == "" {
				return errors.New("managed LiteRT install directories are missing")
			}
			python := filepath.Join(toolDir, "litert-lm", "bin", "python")
			moduleRoot := filepath.Join(toolDir, "litert-lm", "lib", "python3.13", "site-packages")
			for _, path := range []string{binDir, filepath.Dir(python), moduleRoot} {
				if err := os.MkdirAll(path, 0o755); err != nil {
					return err
				}
			}
			if err := os.WriteFile(filepath.Join(binDir, "litert-lm"), []byte(fakeLiteRTLM(contract.PackageVersion)), 0o755); err != nil {
				return err
			}
			components := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' 'litert-lm-api=%s' 'litert-lm-builder=%s' 'ai-edge-litert=2.2.0' 'sentencepiece=0.2.2'\n", contract.PackageVersion, contract.PackageVersion)
			if err := os.WriteFile(python, []byte(components), 0o755); err != nil {
				return err
			}
			for _, patch := range contract.Modules {
				module := filepath.Join(moduleRoot, filepath.FromSlash(patch.InstalledModulePath))
				if err := os.MkdirAll(filepath.Dir(module), 0o755); err != nil {
					return err
				}
				source, ok := sources[patch.SourcePath]
				if !ok {
					return fmt.Errorf("missing LiteRT source fixture %s", patch.SourcePath)
				}
				if err := os.WriteFile(module, source, 0o644); err != nil {
					return err
				}
			}
			return nil
		},
	})
	candidates, err := installer.List(context.Background())
	if err != nil {
		t.Fatalf("list managed LiteRT candidates: %v", err)
	}
	for _, candidate := range candidates {
		if candidate.Kind != runtimeinstaller.KindLiteRT {
			continue
		}
		if _, err := installer.Install(context.Background(), candidate.Key); err != nil {
			t.Fatalf("install managed LiteRT fixture: %v", err)
		}
		managed, err := installer.SelectedLiteRT(context.Background())
		if err != nil {
			t.Fatalf("resolve managed LiteRT fixture: %v", err)
		}
		return managed
	}
	t.Fatal("no managed LiteRT candidate is available for this platform")
	return runtimeinstaller.ManagedLiteRT{}
}

// Official 0.18.1 wheel sources are fixtures because the subprocess validates their pinned hashes.
func decodeLiteRTSourceFixtures() (map[string][]byte, error) {
	encoded := map[string]string{
		"python/litert_lm/engine.py":                               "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",
		"python/litert_lm_cli/config_schema.json":                  "H4sIAAAAAAAA/82Wy27bMBBF9/4KQcnStuQWbYPsgq4LdF8UBEWOZMbiA+TIqBH43zuk/EQtpHGFOhvTuEPOHF1pSL5Msiy/D2IJmuePWb5EdI9F8RysmfXq3PqmkJ7XOCu/FL12l0/jOlTYQlz15NxXa2rV7PSNS7KtnkFgrzlvHXhUECjyQgppEmretXgQIoqHOi69KyiojEJlTSi+WQntrkKauZ32GXQMhNMEF2onnUuZkvH2+58kbylNxSf734QxlBp9Byl+ku747Kd5/wL/gn1Jr7hYgZFn4kmagF6Z5pAmxcB0mmI/cuG6fJrlTT8YGn6eTbwXVmswmN6wlCAzZbI1+EBPkpXzxad5mR/mb49LY2KGSw9cMmE7g0N0yiA04M/xNHmlE+FiHBreSWXZuzRqreKU98kmOLX6VUhShVWE0aCt3yQsOxaV5r8Y1WFoybFw2w8LQVNPcuz8oE+EWg1zlPNyJBLrmBuHgQzeuzQm3eq2ryoADLbXRYKrK1EjMgmCdncWEFxg9ImwsDHixgY4EF3LUa2hx4vtO0BUWdsCNyMZgktlVv+9Gqs62cC1J89srKNHkOE8nvxMcuRsV/7tW2rtPn6IG2ntFp/jSPyHPw//tLfu7zSvXZTibeZ475lsJ78B9n/tVDoKAAA=",
		"python/litert_lm_cli/config.py":                           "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",
		"python/litert_lm_cli/commands/serve/util.py":              "H4sIAAAAAAAA/+1ZW28buRV+168gJg+RFtIkTdsUVaECWttphNpWYClJF0EwpmYoic1oOOVwbGvT/Peew8vcNCPL7W4XLTZAbIs8PDee20c9I2ci3Uu+2Sry6uWr12S5ZWR+fnVJprnaCpn5vWe9Z+SShyzJWETyJGKSKCCapjSEX3ZnSD4wmXGRkFf+S9JHAs9ueYM/AYe9yMmO7kkiFMkzBix4RtY8ZoQ9hCxVhCckFLs05jQJGbnnaqvFWCagBvnBshArRYGaAn0Kn9ZVOkKVVlj/2yqVjl+8uL+/96nW1hdy8yI2lNmLy9nZxfXiYgQa6zPvk5hlGZHsHzmXYOtqT2gKCoV0BWrG9J4ISehGMthTAhW+l1zxZDMkmVireyoZcIl4piRf5armLaceGF0lAH/RhHjTBZktPPL9dDFbDIHHx9ny7fz9knyc3txMr5eziwWZ35Cz+fX5bDmbX8OnN2R6/QP56+z6fEgY+ArEsIdUov6gJEc/sgidtmCspsBaGIWylIV8zUOwK9nkdMPIRtwxmYA5JGVyxzO8zQzUi4BLzHdcUaVXDozyez3P8xZbik4LhWQkVzwGz7BMi9vRhG6Q7yVX7GY5urwiGZN3uBLzNQv3IfjdBxa93lqKHQmCda5yyYIADRFSgRIQNkZ8r2fX8HJ95MOkW8pE+IWpgiKEq/tSfAKFmFRBvDNCio/BKucxWlSjK9eb5MDVkUK87kRyhGAnIhb3er0wpnAxxvzLq4VWul8xwH+7XL4zy4NxjxDwxVmeKWCLG8QQESVp+MXeTwZBxBJVcSlLwMes6tEecJoqG2sZ8iUVNQ39WCf8AReeZArzcIjRdC1wZa1TlydwrzTmP2J0IUNtYsAjw4hHoBSEFWhr81LvkzCXEnbiPYkFjSBMIHlw14hDKT2TsijLMF6BsSyxfCG2Iswvt4olRCcoMrHMK8wqbHb0IUjyXaAEnMsMN1jju3xHYH1lNdW7cKHJmm9yjGOXJ5a5Va9VxB3HVAlOUBiZGmrgFIpI144aL5pHXJzKShN3cgoVv9M5E0RU0UDtU3vb5Q7BHYI7JVNzYeyBhTmStN5NJYrAgxFK74ont98ZWZZ5V3yVAh6LtFJUe8wNraSal0r2p8db06ZWF5WMnxYeJXNzrgi81ksupTwpcEoh+thxGTSOxT2LAgFTAscUmpoF6Ec3C2JXLWkUYQsK1nTH4/2YLHRBdsvELJM+8zc+mb4JZtcXS5Rl/3w98E3tw8IVsTU0AgyHIOhbBTMWr4fF31gTA8t6TFSexuwTdNYhxJD67MhuoJmzTL2FNhYzeYZ1eKwD/lO1/H5PM4aVtk5dMDnwQEWY7/ufyYT0B0g8MEV2KzI1JAEs17Xs2UD3xh4WQCQbV0zz6+7D49p/vvOPps1yKP/9gV84py5j2GbyoFfKqNsCQhorJelhryhW/AuTzf80zWFSZrI+WaYq+KiLqIjVkuv3NlC72DZqOVx0F2kz6U6W0cij08+1ltvy+LTYP4ftJZbcDk7HimvlAtze8ZtoK59H7qSlHJ7sge6K92+weOI1uBELS1I9/vuP57kbuXDXDFzS7EMF1QRQ9amuYkYA2TLoJzJDEADJA9RZKhBR+JXaBToGlq6Ptg3I6M9aV5PxJtl0hQC7LaG/YarvzfWWN2grvnAAaCgMdZqptWtIvAadN4SKNOiZakSzAKZyPPuGxhkrqtB3ugo1i1u1IGWlFX1vGoZQX0ZnIlFSxCPdBUZW2SFyG9ijFYFLmRt5DOZSZzQ41f3508k3xwedpz9QuUc1a9491NU5x60/UZ0rBqA5Qvd7f7lYDsm7+QJ+zt9p1OZ1amfX8V8737cmQLxhlRJJYMAZYTEZWrzOf6RmavvbyAY5i0YfASAWRwe1LlIN04GL3UgEVuVG6BLyjKT7GOruGGEs4uIJT+5gXotGCd1VMllb5xKj/+rly0oLasjsoUiIaoiAoBz/AtvWTOXr98qeP24AKWPYd8MGHMHuXAcSB3Vv2IoQDrrKsKc90Gx+tmrcMEBY7A6wLs6GFWhmUZudexGVF8ZlhCvE/msuocrYaqPx2iXAN8V3jFwhaGY7YIRy6kO1Lfkc0DnZxGIFKbQnWShSGMoqCoD7RS5DfBNR+PoR4fVyyUKciaF2sQd83ABNZJ5omakEFlLjdpFY9KNRqDUlxIB7AM1XfwcmOKyNyMwZpeNuDJ/vwI8ZuQ3g6sBhQXBLoj0EBw+1mnlqWVMpoSHGdnrXN2HcwWEM3eFsypM1gwkeDCg8hBKX+DqRWHHoGFBfP1sYLZ9nJKUGDzoMg4ZhUqHHbExyCF0jU8jCEaAeR/WRGer/gPPVLfri1jaQ5kgEtuUSyQVAbAMCnJMUg/Fb3CeAPkSamaEXZ1NyC/ra6L4FkxPtllUMo142MJhdbmzdcQFfoLbiRuopUKCqytU0obl05cDCowqAwveoZNOA3fMUXUfjykGHI/ChSMJ5O8k/D9P8+ZA835hfCfwatIPvFp51koK1dgSkVi5dS0AbMvPGdJAJzcDEs5Rn7tHjDY/ZtVBvRJ5EF1IK8Ois+jqRgl34ApZStYXiB9GLUBSu34QcdnWwBaqBJvev9E989bFDlWQ2UPvO5bqUWki78zUnqHVGG4maHerUX3uaMfnqmHzTx9dI4WmGmNDxHfRKdxFOIwj4jLnVvv09tAEATpnssPzWx7KOwxUg6zpGhY1bUlRixTY7OOpmk6+V1tR8Q/OXa7wzbR92K//DbAHtJbi4PpufX9z4UAfyQtw390dMVyyeeEZt3b/Qitpk+IsaMX1/Pps7G4K3H4+bofUurCiushH/zh67H5gXqUDoxHF21c/APcO4UV/zrJhQv9EfZ6q9pHloaq84F0CzCLBET+xLp19bzlmgc8AsooS+/hPP4+tyHlOsWEHEzLPCabaV2rTxcHa1oa0A+/sTZbTxOSYDkX6vGh7t0M4UB9Cn36WoGwWhRnSRuFcZGNkdTHJlpaMbYX/DklHCDKAth0t7ypUXMpkULaKgwdnc0hUpNjkoPG3kzUCedMV42+FmaZo0ilXbmUYhmNQrQ+uJ1hudtN6APj9w47/UnajL7wY16K8bfBZuRelys5apfcyqQz6MHTA3joqBsPI+alrIuNIFhkVP9hosyNfmxQBxs+d+7biGb4MamgB+m4m3Zwg3KhsmTs3PZ2Q5P5+PyerF73/z25d/eP3yd3+EcWyRp+a7jjxWPI11M66/yGd6PIGBH2Y9y0g2jO/fb3m4td+OyTzVow6MqEJ/swVeBG6ZHSo6LsF3A5staOXPwbFj9TeIRoIcbJVt5+BQs443CQ66b5Og2dgO9tvrkXn/aAu/avCtvVlLsBXv/Rhv1m4cgr4BgMVwCPfUQGX8X/irCYSKtlTh4CLImjNpBurQQEmYnPCdmG8SIdmnFY1G0JNzRD0jNO9za8ObdES0k1n39KT+sXjTrXp7UvvkSIpuN6n1PbfNEsS/QVubmrQtFpJb7nHSttgQtIIJc7uj8ssEXyrcZg5jD07vq3wNQ2gWAI6gcQCID6d7kRS05Q36BTLr61bdmRe2uLXlRaVvHGRGS7PoypHuDtGVNAdtoSN5mr3geA51NABb9V2Rf+ShovFY+3M9WTTfIurvwKc+SjS/ljvxeeL/A5qeBi0bD+y/YsxfMeb/Fsb8ZcBfF0JplMfTsMrh11ePoZaDb7BOxS9dX1+dBkY6vrlqhyWPw4qGs34agNGs+f8h1HgyfnjUTD+MRcb6J1K3jMht4XKEqHvW7g6GI6StA/yjk3nFh80hvXlhJ43rvdLxXVN7vbP9/OP7f2Egb59kDyOmOdO2RszhdNsWM91z7pHo6Zpfu6OoWT7qQ+m/ADqqgSjAKwAA",
		"python/litert_lm/embedding_engine.py":                     "H4sIAAAAAAAA/+1b3XPbNhJ/11+BUV7EVKZzebi50Y07VWz1qqljd2S5vU7Gw4EoSGJDkSoJ2lZ7/d9vFx8kAJIybTm9h2seYolY7P72A4tdAnpDztPdPovWG07ev3v/dzLfMHJ98fGSjAu+SbPc773pvSGXUciSnC1JkSxZRjgQjXc0hD9qZEh+ZFkepQl5778jAyToq6G+90/gsE8LsqV7kqScFDkDFlFOVlHMCHsM2Y6TKCFhut3FEU1CRh4ivhFiFBOAQX5WLNIFp0BNgX4H31YmHaFcABb/NpzvRqenDw8PPhVo/TRbn8aSMj+9nJ5Prm4mJ4BYzLlNYpbnJGO/FlEGui72hO4AUEgXADOmDyTNCF1nDMZ4ioAfsohHyXpI8nTFH2jGgMsyynkWLQpuWUvDA6VNArAXTUh/fEOmN33yYXwzvRkCj5+m8++ub+fkp/FsNr6aTyc35HpGzq+vLqbz6fUVfPuWjK9+Jt9Pry6GhIGtQAx73GWIH0BGaEe2RKPdMGYBWKUSUL5jYbSKQtArWRd0zcg6vWdZAuqQHcu2UY7ezAHeErjE0TbilIsnNaX8Xr/fn2wXbLmE2ZNkHSXgwAxsB3Qo7zLibDY/ufzoA2Gvt8rSLQmCVcGLjAUBok0zDpIgNqSMXk89C/l+x3L9bUk5DWOa59UjlhRbyRAoEbt6Pk72Q9D914JBNCmRvh6MEs6yFQ2BjRwIVqtIDwZrxoM4WjQMTZNdwS8AxBxQ6fEt2BzMl5eSi2WUftjzinkjxbcQ+m0E5ykATHjb8HQL3w5KEBSHJMzZI+/1et+g+fwiicBOPWFZqeM1RMIqTh9ueEY5W+8Hgm6a8An89UY9QsCRelC4eANxEgv74/ycxGmyFlEC4b2lj9G22JK82KFwCPuYJWu+kdFAyBtyvimSzyKkxHRcXfilbSIGJaGAEcMWCZkOPkhXhJx/d3v1fTC+ugjGP05m439NyBl5J+TMsyIJAXR3UchvPru9Oh/Pkc3fBJsZg8gVK5dlGS63lcEwspV/ivlkNoOlfUbeozuMAPfLzwPw4W8sOQPwkGY/PwRpEu/FN0/5rFx71zuxfJSD1Dfhn9JCZM0SMByO+Gj8MVfJSMwikJ+zLY2j39iI/LRhIrGAiS7fn5QDQqW04KhsxfaehTzNfDJdkas0YcOeTMGQ6nMx4fyrr2CxitSwZCtaxNwXJBEkkIwHIh3ROODpZ0gplmxa8HQLgEMax3tFTxQ9kfRk8OH6RoucwEeSc5rxUwZxAvtDhMvBeUZxEXoV3iakiqGDF/QOUrVAglwtghHpvBxAhmJcj4s8WicU06KOkIP4bGTSJUEufDdv8lEuvAcBby6DapinKE5h6yj0PsJtQrktgIQfCGNLAJAsFqA1WFuSiW1SuwxwqFBkuOEosWJ2d61VBjGCdpGmMfmPmA2rCv/0WoOshbbFwY2ZsTbd8gJsNDWCVovVibtkhFoOmLF8B6ueqSQwY1gVwG6SO96Gp2BEEa0QlCp3cbZtzArltBG5kGVEnFKuFr0OtEyLUtmldI8xO4bi55OYfAfqgSdJEGYMTBmEgbQ8ajkQQmETHsmNHHGNYP1mYCC9OXrk5GtVH/hhcJ9Gy2CndD4XHKF2kZUHv9yWOzfZpWL3J2JjpMgTjQFKKL5iUyKY0sFPCaQMqB8GKB/zR+ZJcyDGYIE7MLhKGA3KjHTJBv2Cr07+0fcE1Q7wnqEWfgw0EH/x1tBR6T1QgU/s6sKfT/49HxqChpgRBtV3KUL+D2CxrAZ5I8UtoxE4aVYkPNqyCW5Sg/63FAoCUblKyXXjKNyZ3N6AHfoubjIF1g+ttuAw+P9mkEFVlA2r8stTNmqaUU3wNMi6KcUXuQJjuaTxn2iO0h2oL4joIk9jWKvBjvLNkPSzRd8jFPb9UWlKi/PKB3WXA2Wq7To4yi/Tj1BhPdMxSuhxzhGpS1jRdpNi3u6qqkIfVrX4IVdVE/6nrhIly3HOGt9eTK+f6axS7Cu4S1jSdlfJvmdaTspAzFLAqn+bVGVSKHM19nzMLm9H5Hd8KKzt/QGSeu7+KPtTtVN8pIloi3BrhGBh4T6EVh/Lw6ppraYSOVf3LWL3AttHPAi0wXMWr3QhuoUEGAtPi71LP17QELb+5choQ/0P8hnGUu2hf/7D7cDTs1X5cIiJVUToedLMz54W4muTYBllevttoNlGiYpAWbQ2lDIlKX3sStq9TtIz3r79/ECzdS6LBniodygWEznS0y6Cjrh0DnCpvhgUi9In6pMxZnsBSOwHBqVldyC0vht0paGBpvxs4nWMjKidRya1Y2ekdh7VtXFNXanljvSMyZCJgFC/NVGpSg7Jel2kDrdScytdOYnj2zTMeyVrI8mVa1zz1fS1nOd6eOiMKOv7iDmhW1atLkIGTQ42KDErNsYA5i6hTJ2Z5fNGXnaUuKysdKy1flE2drLgjeKFeRJ58Wyv2dr7oGW3oZk9IDl51eZVKqSV5RvcwIIwBXz4agQ1QM2qKeSZzs7RfMU2kJzzgcHIDKLhASDGFO+AupZTuiht+/nLqC5lPMMA7aCazeCko1Hv5VhLJjZGF6Gd7p7ySpM/rg4HocK7jHLIBuEGdbBVe4lyLUy7xmPL9I6haeeeLrZwEtoXMYmS8ULLdEN49NptsY+9TL6IeaSIF1qnE75DK7pWQDSmpOdr5fI9vNYba5ZmvG4J81p4Hb5P4G2qmhrxthVRrwS7hf1h9G3lW6VEz8RT1WtdSzBVeWm5hlFkqeJUgaXgY4oW1T6uogQPBEaWBl0tCpUhs3ADl292GTTqGd+r1q6qH0VOEe8bc62Eal7dSrOJj1qzFZN679XAU3cIDQztRHmIr6qyG9g7/UqDFCvhvEyI3es0yKgKBNPC7QyrSqHJX24iMjFbPMVrcWQrG3+YKI5h5DvwXB0a67PGKFEnFkN8SyyaFgjvIoHYUe+K3WhwU1wTVjcJdcaqjoxeC6ub3trDrZZ5ukJeslxcp6idBqmDILwloE7ouoE+0JTKA4UNCz8HNI7uDZAVvDJjG+kOkrSZoJvSk3vBYUNzQmOspvdkwVhCwjjN2dKXvZSI7nS7w3d9ZRpqekmkXmXlzvEGfNK3Fz5ZA3d6YqrOemunv5C73UeywRV2aDwnkqcmEq57TqQvjEBU3EdL8KMMPY3bl1vIOKs60kqlqYxSccYy1BoIN+M50GkZvhATkig3TmJy/0lNUVKWxrF9rk0GzF/75aGgeOYpnCowNdRxUjeI4EojcRPGNoU649YGM9/eGCGnNlW7KtU2GZIBvgrUOnplKYovLNF1nzTlnRgw3yVrErRdyVBJUzbqtHdrWrV5ew2tvyLxq0P/F5QxWo7o2DUju2AxYA/rQpuKLU3UeKR7LMpGph0QN847jL7xkPl4/I1sD2gAuXvwBCjvkCLGcfex4A1WHUxuUB/C94pVuYm1UzXeiLtzSS5X5xJni7zQeE5eIpZn5J7I1vgJSwGRL+40P3kTJaBZRvfAb+C+kH0rToJMqZ43eGt917sjJMpnNQlt+2Bl82orHlpAh3VQQ9OuvZrj0asaYOd+QwKsMr3fL91g5EUiL9A8pXWm9hHxSlxEs8ZTraR7GnfL1RYzmFWwvIGd0rvkivfjBNavyTvznUWTGaYJTIuW9s0QuRFKefrKhN+vBFbEEJniOsdAC/8U3akwxBjMaIKlImDx7ipvyGqutvMOSrZn5Sct02n3nlqspd1Up2fb7Fm9ow43xcmIvhIbaCuqyMRatYexGme2irPg2FY7QhvFw82hClJSjFrqxvaC8tiKUlzpqfnyrl5XVrc05a0jIgBj8YdXrll+sJh0tTOnDcnDhmWwfqE91A8xw+vrPdWBjFmCNlWfp39q8SlMh+LrNWi6+AWKzbxjrSlsE6jsJDKmZTUZp2VZtdS2FJ4T/zkRgataLld0FFhU3s63PNH48hVIWyvcOgIfr4gny8EnmHanF5NZ8bZPETUwTPOUBWA5B9bak8o5m5yh2FEF818V818V818V87Ow/gkVs8yCZvmo08A42RtLn+CrKE2H/OQ+ZNbEaKSAQ01cZVZvUAoS1c1Q50X8bYS4xjxwk5WR+oD2iEoe82PJyk11PnvkmBK1CM8S+kS9X06CWr/OoMGiOgGXvCvqJqtCNai2pIq73ZBIGS7MH66nV/PJzEXtOS55+8mIH01LYWsAfkPyBC/PmCsKkkyUcA1KK8K7ErsuL/X+Ue9ontsT2fWdzcvojpzxug1diianuDSVRd0Rc0EaQ9pyDX1XaZUXN18STlsLhvqUcjq3T3nVjFkaWohrWZGoS/I6jdSLXDOpELfrsaB6Vh/WtYO28UOX5fjHwg+Zo8FHjn9s17S4x5ECmhkOAyRNzSLF39Ut2SP5PfrD71scTCiv1kK/ehPdvY1+xUa6DDGdVx3T13vkmm+MbvzM7cV/Ub34L629eN1DZvSLPl0hPK4Rz81OvAzZL92O19qCY1pyPN9pOlDCHhfH1MmJPB7C2MmACcXnCbSB9wwNmRYZHp3qjq7lLMottOyXUF32l/KA22ZeNlnyN9cT8QfsN8KfNe720MvyEf5AGX/xfLbIUro8YZrmJKTFelPdGtvRPLc8Zl0f0Nc65SVphnEfBJX1Gq5jW6d8xtRHcb9avPFA3AHu4up3QfgVYt34xuVPhhwPCXzSf17FGQ/tgyaHWuT/BdGzv08iPwAA",
		"python/litert_lm_cli/commands/serve/openai_embeddings.py": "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",
	}
	decoded := make(map[string][]byte, len(encoded))
	for path, value := range encoded {
		compressed, err := base64.StdEncoding.DecodeString(value)
		if err != nil {
			return nil, err
		}
		reader, err := gzip.NewReader(bytes.NewReader(compressed))
		if err != nil {
			return nil, err
		}
		contents, readErr := io.ReadAll(reader)
		closeErr := reader.Close()
		if readErr != nil || closeErr != nil {
			return nil, errors.Join(readErr, closeErr)
		}
		decoded[path] = contents
	}
	return decoded, nil
}

func envValue(env []string, name string) string {
	prefix := name + "="
	for _, value := range env {
		if strings.HasPrefix(value, prefix) {
			return strings.TrimPrefix(value, prefix)
		}
	}
	return ""
}

func smokePorts(t *testing.T) (int, int) {
	t.Helper()
	reserve := func() int {
		listener, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatalf("reserve port: %v", err)
		}
		defer listener.Close()
		return listener.Addr().(*net.TCPAddr).Port
	}
	return reserve(), reserve()
}

func waitForSmokePort(port int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 100*time.Millisecond)
		if err == nil {
			_ = conn.Close()
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return false
}

func assertSmokePortsReleased(t *testing.T, ports ...int) {
	t.Helper()
	for _, port := range ports {
		listener, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err != nil {
			t.Fatalf("smoke listener still active on %d: %v", port, err)
		}
		_ = listener.Close()
	}
}

func missingWSLDistroOutput(output []byte) bool {
	return strings.Contains(string(output), "Windows Subsystem for Linux has no installed distributions")
}

func windowsBashSkipReason(err error, output []byte) string {
	if err == nil {
		return ""
	}
	if missingWSLDistroOutput(output) {
		return "bash is backed by WSL, but no WSL distribution is installed"
	}
	return "bash is installed but not usable on Windows"
}

func fakeLiteRTLM(version string) string {
	return `#!/usr/bin/env bun
const http = require("http");
const fs = require("fs");
const os = require("os");
const path = require("path");

const args = process.argv.slice(2);
const registry = process.env.LITERT_LM_DIR || path.join(os.homedir(), ".litert-lm", "models");

if (args[0] === "--version") {
  console.log("litert-lm, version ` + version + `");
  process.exit(0);
}

if (args[0] === "list") {
  console.log("Listing models in: " + registry);
  console.log("ID              SIZE");
  if (fs.existsSync(path.join(registry, "gemma4-litert", "model.litertlm"))) {
    console.log("gemma4-litert   2.4 GB");
  }
  process.exit(0);
}

if (args[0] === "import") {
  const destination = path.join(registry, args[2].replaceAll("/", "--"), "model.litertlm");
  fs.mkdirSync(path.dirname(destination), { recursive: true });
  fs.copyFileSync(args[1], destination);
  process.exit(0);
}

if (args[0] === "delete") {
  fs.rmSync(path.join(registry, args[1].replaceAll("/", "--")), { recursive: true, force: true });
  process.exit(0);
}

if (args[0] === "run") {
  const isProbe = args.some((arg) => arg.includes("G0LITELLAMA_PROBE_OK"));
  const hasAttachment = args.some((arg) => arg.startsWith("--attachment="));
  console.log(isProbe ? "G0LITELLAMA_PROBE_OK" : hasAttachment ? "fake multimodal response" : "OK.");
  process.exit(0);
}

if (args[0] === "serve") {
	if (process.env.FAKE_LITERT_MODE === "hang") {
	  setInterval(() => {}, 1000);
	  return;
	}
  let host = "127.0.0.1";
  let port = 9381;
  for (let index = 1; index < args.length; index += 1) {
    if (args[index] === "--host") {
      host = args[index + 1];
      index += 1;
    } else if (args[index] === "--port") {
      port = Number(args[index + 1]);
      index += 1;
    }
  }

  const server = http.createServer((req, res) => {
    if (req.method === "GET" && req.url === "/v1/models") {
      res.writeHead(200, { "content-type": "application/json" });
      res.end(JSON.stringify({
        object: "list",
        data: [
          { id: "gemma4-litert", object: "model" },
          { id: "gemma4-litert,gpu", object: "model" }
        ]
      }));
      return;
    }

    if (req.method === "POST" && req.url === "/v1/chat/completions") {
      let body = "";
      req.on("data", (chunk) => { body += chunk; });
      req.on("end", () => {
        const request = JSON.parse(body);
        const multimodal = (request.messages || []).some((message) =>
          Array.isArray(message.content) && message.content.some((part) =>
            part?.type === "image_url" || part?.type === "input_audio"));
        res.writeHead(200, { "content-type": "application/json" });
        res.end(JSON.stringify({
          choices: [{ message: { role: "assistant", content: multimodal ? "fake multimodal response" : "OK." } }]
        }));
      });
      return;
    }

    res.writeHead(404, { "content-type": "text/plain" });
    res.end("not found");
  });

  server.listen(port, host);
  const shutdown = () => server.close(() => process.exit(0));
  process.on("SIGTERM", shutdown);
  process.on("SIGINT", shutdown);
  return;
}

console.error("unsupported fake litert-lm args: " + args.join(" "));
process.exit(2);
`
}
