package defaults

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestRollChopScriptCommandSequence(t *testing.T) {
	want := []string{"-Lx", "roll", "-Lx", "roll", "chop"}
	for failAt := 0; failAt <= len(want); failAt++ {
		t.Run("fail-at-"+strconv.Itoa(failAt), func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Mkdir(filepath.Join(dir, "zod"), 0700); err != nil {
				t.Fatal(err)
			}
			stub := `#!/bin/sh
echo "$1" >> commands
if [ "$(wc -l < commands)" -eq "$FAIL_AT" ]; then
	exit 17
fi
`
			if err := os.WriteFile(filepath.Join(dir, "urbit"), []byte(stub), 0700); err != nil {
				t.Fatal(err)
			}
			cmd := exec.Command("bash", "-c", RollChopScript)
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "FAIL_AT="+strconv.Itoa(failAt))
			output, err := cmd.CombinedOutput()
			calls := want
			if failAt == 0 {
				if err != nil {
					t.Fatalf("%v: %s", err, output)
				}
			} else {
				var exit *exec.ExitError
				if !errors.As(err, &exit) || exit.ExitCode() != 17 {
					t.Fatalf("expected exit 17, got %v: %s", err, output)
				}
				calls = want[:failAt]
			}
			got, err := os.ReadFile(filepath.Join(dir, "commands"))
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(strings.Fields(string(got)), calls) {
				t.Fatalf("got %q, want %v", got, calls)
			}
		})
	}
}
