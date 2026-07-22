package supervisor

import (
	"strings"
	"testing"
)

func FuzzSplitCommandLine(f *testing.F) {
	seeds := []string{
		"",
		"   \t\n",
		`runner --model models/gemma.litertlm`,
		`runner --model C:\models\file.litertlm`,
		`"C:\Program Files\LiteRT\litert-lm.exe" --model "C:\model dir\file.litertlm"`,
		`runner --name two\ words --label "quoted \"value\""`,
		`runner 'single quoted arg' "double quoted arg"`,
		`runner "unterminated`,
		`runner 'unterminated`,
		`runner trailing\`,
	}
	for _, seed := range seeds {
		f.Add(seed)
	}

	f.Fuzz(func(t *testing.T, line string) {
		args, err := splitCommandLine(line)
		if err != nil {
			if strings.TrimSpace(err.Error()) == "" {
				t.Fatalf("splitCommandLine(%q) returned an empty error", line)
			}
			return
		}
		if len(args) == 0 && strings.Trim(line, " \t\n\r") != "" {
			t.Fatalf("splitCommandLine(%q) returned no args without an error", line)
		}
	})
}
