package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// A program reading --format json parses stdout whole, so a banner, a warning or an
// error message there breaks it as surely as a malformed document. This runs the
// built binary over a local graph and checks every command keeps stdout to JSON
// alone, says everything else on stderr, and on failure prints nothing to stdout.

const (
	// userDataLiteral is a launch configuration's bootstrap script, base64 as AWS
	// returns it. userDataProbe is a piece of it, so that a truncated table cell would
	// still be caught.
	userDataLiteral = "IyEvYmluL2Jhc2gKZXhwb3J0IEpTT05fQ0xJX1RPS0VOPWh1bnRlcjI="
	userDataProbe   = "ZXhwb3J0IEpTT05fQ0xJX1RPS0VO"

	jsonCLIInfraNT = exitGoodInfraNT +
		"<lc-1> <cloud:id> \"lc-1\" .\n" +
		"<lc-1> <cloud:name> \"web-lc\" .\n" +
		"<lc-1> <cloud:userData> \"" + userDataLiteral + "\" .\n" +
		"<lc-1> <rdf:type> <cloud-owl:Launchconfiguration> .\n"
)

func TestJSONStdoutHoldsOnlyJSON(t *testing.T) {
	bin := build(t)
	home := graphHome(t, map[string]string{"eu-west-1/infra": jsonCLIInfraNT})

	// The first command in a fresh home goes through the first-install path, which
	// greets the user. The greeting must not land in the JSON.
	t.Run("first run", func(t *testing.T) {
		stdout, stderr, exit := runLocal(t, bin, home, "list", "instances", "--local", "--format", "json")
		if exit != 0 {
			t.Fatalf("exit = %d, want 0\n%s", exit, stderr)
		}
		if !strings.Contains(stderr, "Welcome") {
			t.Errorf("a fresh home should get the first-run banner on stderr, got:\n%s", stderr)
		}
		if !json.Valid([]byte(stdout)) {
			t.Errorf("stdout is not JSON:\n%s", stdout)
		}
	})

	jsonCases := []struct {
		name  string
		args  []string
		check func(t *testing.T, stdout string)
	}{
		{name: "list a type", args: []string{"list", "instances", "--local", "--format", "json"}},
		{
			name: "list launch configurations withholds UserData",
			args: []string{"list", "launchconfigurations", "--local", "--format", "json"},
			check: func(t *testing.T, stdout string) {
				withheld(t, stdout)
			},
		},
		{
			name: "list a service withholds UserData",
			args: []string{"list", "infra", "--local", "--format", "json"},
			check: func(t *testing.T, stdout string) {
				withheld(t, stdout)
			},
		},
		{
			name: "list ids",
			args: []string{"list", "instances", "--local", "--ids", "--format", "json"},
			check: func(t *testing.T, stdout string) {
				var ids []string
				if err := json.Unmarshal([]byte(stdout), &ids); err != nil {
					t.Fatalf("--ids --format json should be an array of strings: %s\n%s", err, stdout)
				}
				if len(ids) != 1 || ids[0] != "i-1" {
					t.Errorf("ids = %q, want [i-1]", ids)
				}
			},
		},
		{name: "show", args: []string{"show", "i-1", "--local", "--format", "json"}},
		{
			name: "show a launch configuration withholds UserData",
			args: []string{"show", "lc-1", "--local", "--format", "json"},
			check: func(t *testing.T, stdout string) {
				withheld(t, stdout)
			},
		},
		{
			name: "show --values-for UserData prints it",
			args: []string{"show", "lc-1", "--local", "--values-for", "UserData", "--format", "json"},
			check: func(t *testing.T, stdout string) {
				if !strings.Contains(stdout, userDataLiteral) {
					t.Errorf("asked by name, UserData should be printed, got:\n%s", stdout)
				}
			},
		},
		{name: "inspect port_scanner", args: []string{"inspect", "-i", "port_scanner", "--local", "--format", "json"}},
		{name: "inspect open_buckets", args: []string{"inspect", "-i", "open_buckets", "--local", "--format", "json"}},
		{name: "inspect bucket_sizer", args: []string{"inspect", "-i", "bucket_sizer", "--local", "--format", "json"}},
		{name: "config", args: []string{"config", "--format", "json"}},
		{name: "config get", args: []string{"config", "get", "aws.region", "--format", "json"}},
		{name: "switch", args: []string{"switch", "--format", "json"}},
		{name: "version", args: []string{"version", "--format", "json"}},
		{name: "--version", args: []string{"--version", "--format", "json"}},
	}
	for _, c := range jsonCases {
		t.Run(c.name, func(t *testing.T) {
			stdout, stderr, exit := runLocal(t, bin, home, c.args...)
			if exit != 0 {
				t.Fatalf("exit = %d, want 0\nstderr:\n%s", exit, stderr)
			}
			if !json.Valid([]byte(stdout)) {
				t.Fatalf("stdout is not JSON:\n%s\nstderr:\n%s", stdout, stderr)
			}
			if c.check != nil {
				c.check(t, stdout)
			}
		})
	}

	// A whole-command failure is an error on stderr and exit 1, in JSON mode too:
	// half a document, or an error object a program has to know to look for, is worse
	// than nothing.
	//
	// Not covered here: `show <ref>` found locally but gone after the autosync refresh,
	// which exits 1 through the same exitOn(decorateWithSuggestion(...)) as the misses
	// below. Reaching it takes a sync, and these tests never call AWS.
	failureCases := []struct {
		name   string
		args   []string
		stderr []string
	}{
		{
			name: "show a miss carries the sync-off hint",
			args: []string{"show", "nope", "--local", "--format", "json"},
			// kms, secretsmanager and ssm sync are off by default.
			stderr: []string{"not found", "are off"},
		},
		{
			name:   "show a typed miss names its service",
			args:   []string{"show", secretARN, "--local", "--format", "json"},
			stderr: []string{"not found", "aws.secretsmanager.sync is off"},
		},
		{name: "whoami --local", args: []string{"whoami", "--local", "--format", "json"}},
		{
			name:   "a format the command cannot print",
			args:   []string{"whoami", "--format", "csv"},
			stderr: []string{"--format table or --format json"},
		},
	}
	for _, c := range failureCases {
		t.Run(c.name, func(t *testing.T) {
			stdout, stderr, exit := runLocal(t, bin, home, c.args...)
			if exit != 1 {
				t.Errorf("exit = %d, want 1\nstderr:\n%s", exit, stderr)
			}
			if stdout != "" {
				t.Errorf("stdout should be empty on failure, got:\n%s", stdout)
			}
			for _, want := range c.stderr {
				if !strings.Contains(stderr, want) {
					t.Errorf("stderr missing %q, got:\n%s", want, stderr)
				}
			}
		})
	}

	// The text formats are what scripts already parse; JSON must not have moved them.
	t.Run("list a service table withholds UserData", func(t *testing.T) {
		stdout, stderr, exit := runLocal(t, bin, home, "list", "infra", "--local")
		if exit != 0 {
			t.Fatalf("exit = %d, want 0\n%s", exit, stderr)
		}
		if strings.Contains(stdout, userDataProbe) {
			t.Errorf("the bootstrap script was printed:\n%s", stdout)
		}
		if !strings.Contains(stdout, "withheld") {
			t.Errorf("UserData should be listed with a notice:\n%s", stdout)
		}
	})
	t.Run("list ids stays one id per line", func(t *testing.T) {
		stdout, stderr, exit := runLocal(t, bin, home, "list", "instances", "--local", "--ids")
		if exit != 0 {
			t.Fatalf("exit = %d, want 0\n%s", exit, stderr)
		}
		if stdout != "i-1" {
			t.Errorf("stdout = %q, want %q", stdout, "i-1")
		}
	})
	t.Run("list csv stays csv", func(t *testing.T) {
		stdout, stderr, exit := runLocal(t, bin, home, "list", "instances", "--local", "--format", "csv")
		if exit != 0 {
			t.Fatalf("exit = %d, want 0\n%s", exit, stderr)
		}
		if strings.HasPrefix(stdout, "[") || !strings.Contains(stdout, "i-1") {
			t.Errorf("want csv rows, got:\n%s", stdout)
		}
	})
}

// withheld fails the test if stdout carries the bootstrap script or lacks the notice
// that replaces it.
func withheld(t *testing.T, stdout string) {
	t.Helper()
	if strings.Contains(stdout, userDataProbe) {
		t.Errorf("the bootstrap script was printed:\n%s", stdout)
	}
	if !strings.Contains(stdout, "withheld") {
		t.Errorf("UserData should be replaced by the withheld notice:\n%s", stdout)
	}
}
