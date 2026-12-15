package main

import (
	"bytes"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/kea"
)

// Tests for config.go: the flag and environment surface.

// parse parses args into flags, failing the test if they do not parse.
func parse(t *testing.T, flags *flag.FlagSet, args ...string) {
	t.Helper()
	if err := flags.Parse(args); err != nil {
		t.Fatalf("parse %v: %v", args, err)
	}
}

// parsedOptions is the production flag set with args parsed into it.
func parsedOptions(t *testing.T, args ...string) (*flag.FlagSet, *options) {
	t.Helper()
	flags, opts := defineFlags("test", io.Discard, commandsPerScrape)
	parse(t, flags, args...)
	return flags, opts
}

// registeredFlag returns the flag defineFlags registers under name, failing
// the test if there is none.
func registeredFlag(t *testing.T, name string) *flag.Flag {
	t.Helper()
	flags, _ := parsedOptions(t)
	defined := flags.Lookup(name)
	if defined == nil {
		t.Fatalf("--%s is not registered", name)
	}
	return defined
}

func TestEmptyEnvValueDoesNotOverrideAFlagDefault(t *testing.T) {
	// An exported-but-empty variable is how a shell wrapper says "unset", and
	// it is common in compose files. Treating it as a value would blank the
	// setting rather than leave the default.

	// Arrange
	flags := flag.NewFlagSet("test", flag.ContinueOnError)
	url := flags.String("kea-url", "http://default/", "")
	parse(t, flags)

	// Act
	problems := applyEnv(flags, func(string) (string, bool) { return "", true })

	// Assert
	if len(problems) != 0 {
		t.Errorf("problems = %v, want none", problems)
	}
	if *url != "http://default/" {
		t.Errorf("kea-url = %q; an empty env value blanked the default", *url)
	}
}

func TestEnvIsConsultedInAStableOrder(t *testing.T) {
	// applyEnv sorts the flag names before walking them, because ranging a map
	// is randomised and the diagnostics would otherwise reorder between runs.
	//
	// The order is read through the injected lookup, which is called once per
	// flag in exactly the order the sort establishes.

	// Arrange
	flags := flag.NewFlagSet("test", flag.ContinueOnError)
	for name := range envForFlag {
		flags.String(name, "", "")
	}
	parse(t, flags)
	var queried []string
	// Env var names in the order their flag names sort. With today's table
	// that is also the env names' own order, so this pins that the order is
	// stable, not which of the two names it follows.
	var want []string
	for _, name := range slices.Sorted(maps.Keys(envForFlag)) {
		want = append(want, envForFlag[name])
	}

	// Act
	applyEnv(flags, func(env string) (string, bool) {
		queried = append(queried, env)
		return "", false
	})

	// Assert
	if !slices.Equal(queried, want) {
		t.Errorf("env consulted in order\n got %v\nwant %v", queried, want)
	}
}

func TestApplyEnvFillsUnsetFlagsAndReportsBadValues(t *testing.T) {
	// The environment fills a flag the command line left unset, an explicit
	// flag beats it, and a bad value is reported rather than swallowed.

	// Each subtest parses its own arguments into the production flags and
	// reads back the flag it sets. --kea-timeout is the only flag settable
	// from the environment whose Set can fail.

	t.Run("env fills an unset flag", func(t *testing.T) {
		// Arrange
		flags, opts := parsedOptions(t)

		// Act
		problems := applyEnv(flags, envOf(map[string]string{"KEA_URL": "http://from-env/", "KEA_TIMEOUT": "12s"}))

		// Assert
		if len(problems) != 0 {
			t.Errorf("problems = %v, want none", problems)
		}
		if got := opts.keaURL.String(); got != "http://from-env/" {
			t.Errorf("kea-url = %q, want the env value", got)
		}
		if opts.keaTimeout != 12*time.Second {
			t.Errorf("kea-timeout = %v, want 12s", opts.keaTimeout)
		}
	})

	t.Run("an explicit flag beats the environment", func(t *testing.T) {
		// Arrange
		flags, opts := parsedOptions(t, "-kea-url", "http://from-flag/")

		// Act
		applyEnv(flags, envOf(map[string]string{"KEA_URL": "http://from-env/"}))

		// Assert
		if got := opts.keaURL.String(); got != "http://from-flag/" {
			t.Errorf("kea-url = %q, want the flag value", got)
		}
	})

	t.Run("an explicit flag equal to its default still beats the environment", func(t *testing.T) {
		// Arrange: --kea-user= is how a deployment turns auth off while a
		// container still exports KEA_USER.
		flags, opts := parsedOptions(t, "--kea-user=")

		// Act
		applyEnv(flags, envOf(map[string]string{"KEA_USER": "exporter"}))

		// Assert
		if opts.keaUser != "" {
			t.Errorf("kea-user = %q, want the explicit empty flag kept", opts.keaUser)
		}
	})

	t.Run("a rejected value is reported and the default kept", func(t *testing.T) {
		// Arrange: the problem names the variable, the flag and the value
		// kept, which is the only place the value in effect shows, and never
		// the value refused, which may be a password set in the wrong
		// variable.
		flags, opts := parsedOptions(t)
		const wantProblem = "KEA_TIMEOUT is not a valid --kea-timeout, keeping 5s"

		// Act
		problems := applyEnv(flags, envOf(map[string]string{"KEA_TIMEOUT": sentinelPassword, "LOG_LEVEL": ""}))

		// Assert
		if len(problems) != 1 {
			t.Fatalf("problems = %v, want exactly 1", problems)
		}
		if problems[0].Error() != wantProblem {
			t.Errorf("problem = %v, want %s", problems[0], wantProblem)
		}
		if opts.keaTimeout != 5*time.Second {
			t.Errorf("kea-timeout = %v, want the default kept after a bad value", opts.keaTimeout)
		}
	})
}

// rejectingValue is a flag.Value that refuses every value, including the one
// it reports holding.
type rejectingValue struct{}

// String reports the value the flag holds.
func (rejectingValue) String() string { return "held" }

// Set refuses the value.
func (rejectingValue) Set(string) error { return errors.New("rejected") }

func TestAFlagThatCannotBeRestoredIsReportedToo(t *testing.T) {
	// A rejected value is answered by restoring the flag to what it held. If
	// that restore fails too, the flag's value is no longer what the first
	// problem says it kept, and that must be reported rather than lost.

	// Arrange
	flags := flag.NewFlagSet("test", flag.ContinueOnError)
	flags.Var(rejectingValue{}, "kea-url", "")
	parse(t, flags)

	// Act
	problems := applyEnv(flags, envOf(map[string]string{"KEA_URL": "http://from-env/"}))

	// Assert
	if len(problems) != 2 {
		t.Fatalf("problems = %v, want the rejected value and the failed restore", problems)
	}
	if !strings.Contains(problems[1].Error(), "could not restore --kea-url to held") {
		t.Errorf("second problem = %v, want it to name the flag and the value it could not restore", problems[1])
	}
}

func TestEveryFlagHasAnEnvEquivalent(t *testing.T) {
	// The container documentation tells people to configure the exporter
	// through the environment, so a flag with no envForFlag row is a setting
	// a container cannot reach.

	// Arrange
	// defineFlags, not a hand-written FlagSet: walking a copy would assert a
	// property of the test's own fixture, and a flag added to config.go with
	// no envForFlag row would leave it green, which is the one thing it exists
	// to catch.
	//
	// --version is deliberately absent from envForFlag (config.go says so):
	// it exits immediately and configures nothing. That exemption is asserted
	// rather than skipped, so silently dropping another flag into it is not
	// possible.
	exempt := map[string]bool{"version": true}
	flags, _ := parsedOptions(t)

	// Act
	var registered []string
	flags.VisitAll(func(defined *flag.Flag) {
		registered = append(registered, defined.Name)
	})

	// Assert
	if len(registered) < 5 {
		t.Fatalf("found only %d registered flags (%v); this guard would be vacuous", len(registered), registered)
	}
	for _, name := range registered {
		_, mapped := envForFlag[name]
		switch {
		case exempt[name] && mapped:
			t.Errorf("--%s is documented as having no env form but appears in envForFlag", name)
		case !exempt[name] && !mapped:
			t.Errorf("flag --%s has no entry in envForFlag", name)
		}
	}
	for name := range envForFlag {
		if !slices.Contains(registered, name) {
			t.Errorf("envForFlag maps %q, which is not a flag", name)
		}
	}
}

func TestFlagDefaultsAreTheDocumentedOnes(t *testing.T) {
	// The flag table in docs/reference/configuration.md states every default,
	// --help prints each flag's DefValue, and the image exposes the default
	// listen port, so a default changed here silently contradicts all three.
	tests := []struct {
		flag string
		want string
	}{
		{"listen", ":9547"},
		{"kea-url", "http://127.0.0.1:8001/"},
		{"kea-user", ""},
		{"kea-password-file", ""},
		{"kea-password", ""},
		{"kea-timeout", "5s"},
		{"kea-service", "dhcp4"},
		{"log-level", "info"},
		{"log-format", "text"},
	}
	for _, testCase := range tests {
		t.Run(testCase.flag, func(t *testing.T) {
			// Arrange
			documented := testCase.want

			// Act
			defined := registeredFlag(t, testCase.flag)

			// Assert
			if defined.DefValue != documented {
				t.Errorf("--%s default = %q, want the documented %q", testCase.flag, defined.DefValue, documented)
			}
		})
	}
}

func TestEnvNamesAreTheDocumentedOnes(t *testing.T) {
	// The flag table in docs/reference/configuration.md and the README's quick
	// start tell people which variables to set, so a renamed variable is a
	// setting every deployment that uses it silently loses.

	// Arrange
	documented := map[string]string{
		"listen":            "LISTEN",
		"kea-url":           "KEA_URL",
		"kea-user":          "KEA_USER",
		"kea-password-file": "KEA_PASSWORD_FILE",
		"kea-password":      "KEA_PASSWORD",
		"kea-timeout":       "KEA_TIMEOUT",
		"kea-service":       "KEA_SERVICE",
		"log-level":         "LOG_LEVEL",
		"log-format":        "LOG_FORMAT",
	}

	// Act
	mapped := maps.Clone(envForFlag)

	// Assert
	if !maps.Equal(mapped, documented) {
		t.Errorf("envForFlag = %v, want the documented %v", mapped, documented)
	}
}

func TestTimeoutFallbackIsTheDocumentedDefault(t *testing.T) {
	// A zero or negative --kea-timeout falls back to kea.DefaultTimeout,
	// which docs/reference/configuration.md states is the same 5s as the
	// flag's default.

	// Arrange
	const documented = "5s"

	// Act
	fallback := kea.DefaultTimeout.String()

	// Assert
	if fallback != documented {
		t.Errorf("a zero timeout falls back to %s, want the documented %s", fallback, documented)
	}
}

func TestTheDefaultsAreSettingsTheExporterRunsWith(t *testing.T) {
	// Started with no flags, the exporter must run: a --kea-url or
	// --kea-service default that keaSettings refuses would stop every
	// deployment that does not set it.

	// Arrange
	_, opts := parsedOptions(t)

	// Act
	_, err := opts.keaSettings(filesOf(nil))

	// Assert
	if err != nil {
		t.Errorf("the default --kea-url and --kea-service are refused: %v", err)
	}
}

func TestKeaSettingsCarryWhatTheFlagsSay(t *testing.T) {
	// The Kea client is built from these settings alone, so a flag lost on
	// the way is one the command line accepts and the exporter then ignores.

	// Arrange
	_, opts := parsedOptions(t, "--kea-url=http://kea.test:8001/", "--kea-user=exporter", "--kea-password=kea-password", "--kea-timeout=3s")
	want := kea.Settings{
		URL:      url.URL{Scheme: "http", Host: "kea.test:8001", Path: "/"},
		User:     "exporter",
		Password: opts.keaPassword,
		Service:  supportedService,
		Timeout:  3 * time.Second,
	}

	// Act
	settings, err := opts.keaSettings(filesOf(nil))

	// Assert
	if err != nil {
		t.Fatalf("keaSettings: %v", err)
	}
	if settings != want {
		t.Errorf("settings = %+v, want %+v", settings, want)
	}
}

func TestKeaSettingsRefuseWithTheFirstProblemFound(t *testing.T) {
	// Settings the exporter cannot run with stop it at start, where the
	// error names the setting, rather than surface later as failed or empty
	// scrapes; the URL is checked first, then the credentials, then the
	// service.
	tests := []struct {
		name string
		args []string
		want error
	}{
		{"an unusable URL", []string{"--kea-url=" + sentinelPassword, "--kea-user=exporter", "--kea-service=dhcp6"}, errKeaURLNotHTTP},
		{"a user without a password", []string{"--kea-user=exporter", "--kea-service=dhcp6"}, errUserWithoutPassword},
		{"dhcp6 service", []string{"--kea-service=dhcp6"}, errUnsupportedService},
		{"empty service", []string{"--kea-service="}, errUnsupportedService},
		{"a password pasted as the service", []string{"--kea-service=" + sentinelPassword}, errUnsupportedService},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			_, opts := parsedOptions(t, testCase.args...)

			// Act
			_, err := opts.keaSettings(filesOf(nil))

			// Assert
			if !errors.Is(err, testCase.want) {
				t.Errorf("keaSettings error = %v, want %v", err, testCase.want)
			}
		})
	}
}

func TestFlagHelpStatesWhatTheCodeUses(t *testing.T) {
	// --help is where a deployment learns how many commands share the scrape
	// budget and which service is implemented, so the help must follow the
	// count it is given and the code.
	const commands = 7
	tests := []struct {
		flag string
		want string
	}{
		{"kea-timeout", fmt.Sprintf("budget %d of these", commands)},
		{"kea-service", "Only " + supportedService + " is implemented"},
	}
	for _, testCase := range tests {
		t.Run(testCase.flag, func(t *testing.T) {
			// Arrange
			flags, _ := defineFlags("test", io.Discard, commands)

			// Act
			usage := flags.Lookup(testCase.flag).Usage

			// Assert
			if !strings.Contains(usage, testCase.want) {
				t.Errorf("--%s help = %q, want it to say %q", testCase.flag, usage, testCase.want)
			}
		})
	}
}

func TestNoSecretFlagPrintsItsValue(t *testing.T) {
	// Whatever prints a flag's value, such as the problem applyEnv reports
	// for a value it refuses, or the usage's defaults, must not print a
	// password or where it is kept: each flag that holds one prints its
	// value as nothing, or as the URL without its credentials. Nor do the
	// options, printed or logged whole.

	// Arrange
	flags, opts := parsedOptions(t,
		"--kea-password="+sentinelPassword,
		"--kea-password-file=/run/secrets/"+sentinelPassword,
		"--kea-url=http://admin:"+sentinelPassword+"@kea.test:8001/")
	var usage strings.Builder
	flags.SetOutput(&usage)

	// Act
	var printed []string
	for _, name := range []string{"kea-password", "kea-password-file", "kea-url"} {
		printed = append(printed, flags.Lookup(name).Value.String())
	}
	flags.Usage()
	for _, verb := range []string{"%v", "%+v", "%#v", "%s", "%p"} {
		printed = append(printed, fmt.Sprintf(verb, *opts))
	}
	var logged bytes.Buffer
	slog.New(slog.NewJSONHandler(&logged, nil)).Info("options", "options", *opts)
	slog.New(slog.NewTextHandler(&logged, nil)).Info("options", "options", *opts)

	// Assert
	for _, text := range append(printed, usage.String(), logged.String()) {
		if holdsSecret(text) {
			t.Errorf("printed %q, want no password or path in it", text)
		}
	}
	if opts.keaPassword.IsZero() || opts.keaPasswordFile.IsZero() || opts.keaURL.password.IsZero() {
		t.Error("a flag's secret was not kept")
	}
}

func TestOnlyTheImplementedServiceIsAccepted(t *testing.T) {
	// Only dhcp4 is implemented; any other service is refused by a message
	// that names the flag and never the value, which may be a password
	// pasted into the wrong setting.
	tests := []struct {
		service string
		want    error
	}{
		{supportedService, nil},
		{"dhcp6", errUnsupportedService},
		{"", errUnsupportedService},
	}
	for _, testCase := range tests {
		t.Run(testCase.service, func(t *testing.T) {
			// Arrange
			service := testCase.service

			// Act
			err := refuseUnsupportedService(service)

			// Assert
			if !errors.Is(err, testCase.want) {
				t.Errorf("refuseUnsupportedService(%q) = %v, want %v", service, err, testCase.want)
			}
		})
	}
}
