package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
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
	flags, opts := defineFlags("test", io.Discard)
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
	// The environment is consulted in the order the flag names sort, so the
	// diagnostics never reorder between runs, as they would if the flag set's
	// map were ranged directly.
	//
	// The order is read through the injected lookup, which is called once per
	// flag.

	// Arrange: registered in an order that is not sorted.
	flags := flag.NewFlagSet("test", flag.ContinueOnError)
	for _, name := range []string{"log-level", "kea-url", "listen"} {
		flags.String(name, "", "")
	}
	parse(t, flags)
	var queried []string
	want := []string{"KEA_URL", "LISTEN", "LOG_LEVEL"}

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
		const wantProblem = "KEA_TIMEOUT is not a valid --kea-timeout, keeping 10s"

		// Act
		problems := applyEnv(flags, envOf(map[string]string{"KEA_TIMEOUT": sentinelPassword, "LOG_LEVEL": ""}))

		// Assert
		if len(problems) != 1 {
			t.Fatalf("problems = %v, want exactly 1", problems)
		}
		if problems[0].Error() != wantProblem {
			t.Errorf("problem = %v, want %s", problems[0], wantProblem)
		}
		if opts.keaTimeout != 10*time.Second {
			t.Errorf("kea-timeout = %v, want the default kept after a bad value", opts.keaTimeout)
		}
	})
}

func TestARejectedValueLeavesTheFlagUntouched(t *testing.T) {
	// applyEnv reports a rejected value as keeping what the flag shows, so
	// every flag a variable sets must leave its value as it was when it
	// rejects one. The flag package's own numeric and duration flags do not:
	// they zero it.

	// Arrange
	flags, _ := parsedOptions(t)
	type rejection struct{ flag, before, after string }

	// Act: set each production flag a variable sets to a value it may
	// reject, keeping what it showed before and after each rejection.
	var rejections []rejection
	flags.VisitAll(func(defined *flag.Flag) {
		if noEnv[defined.Name] {
			return
		}
		before := defined.Value.String()
		if err := flags.Set(defined.Name, "not a value"); err != nil {
			rejections = append(rejections, rejection{defined.Name, before, defined.Value.String()})
		}
	})

	// Assert
	if len(rejections) == 0 {
		t.Fatal("no flag rejected the value; this guard would be vacuous")
	}
	for _, rejected := range rejections {
		if rejected.after != rejected.before {
			t.Errorf("--%s rejected a value and changed from %q to %q", rejected.flag, rejected.before, rejected.after)
		}
	}
}

func TestVersionIsNotReadFromTheEnvironment(t *testing.T) {
	// --version exits immediately and configures nothing, and VERSION is a
	// variable containers commonly export for their own use, so it neither
	// sets the flag nor is reported as a bad value.

	// Arrange: true is a value --version would accept.
	flags, opts := parsedOptions(t)
	env := envOf(map[string]string{"VERSION": "true"})
	var queried []string
	lookup := func(name string) (string, bool) {
		queried = append(queried, name)
		return env(name)
	}

	// Act
	problems := applyEnv(flags, lookup)

	// Assert
	if len(problems) != 0 {
		t.Errorf("problems = %v, want none", problems)
	}
	if opts.showVersion {
		t.Error("VERSION set --version")
	}
	if slices.Contains(queried, "VERSION") {
		t.Errorf("queried %v, want VERSION never looked up", queried)
	}
	if !slices.Contains(queried, "LISTEN") {
		t.Errorf("queried %v, want the other flags looked up", queried)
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
		{"kea-timeout", "10s"},
		{"kea-service", "dhcp4"},
		{"targets-file", ""},
		{"log-level", "info"},
		{"log-format", "text"},
		{"scrape-timeout-offset", "250ms"},
		{"lease-export", "off"},
		{"lease-refresh-interval", "5m0s"},
		{"lease-page-size", "1000"},
		{"subnet-info", "false"},
		{"subnet-info-labels", ""},
		{"subnet-info-refresh-interval", "5m0s"},
		{"allocation-failure-zeros", "true"},
		{"pool-statistics", "false"},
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
	documented := []string{
		"ALLOCATION_FAILURE_ZEROS",
		"KEA_PASSWORD",
		"KEA_PASSWORD_FILE",
		"KEA_SERVICE",
		"KEA_TIMEOUT",
		"KEA_URL",
		"KEA_USER",
		"LEASE_EXPORT",
		"LEASE_PAGE_SIZE",
		"LEASE_REFRESH_INTERVAL",
		"LISTEN",
		"LOG_FORMAT",
		"LOG_LEVEL",
		"POOL_STATISTICS",
		"SCRAPE_TIMEOUT_OFFSET",
		"SUBNET_INFO",
		"SUBNET_INFO_LABELS",
		"SUBNET_INFO_REFRESH_INTERVAL",
		"TARGETS_FILE",
	}
	flags, _ := parsedOptions(t)
	var queried []string

	// Act: the variables applyEnv looks up on the production flags.
	applyEnv(flags, func(name string) (string, bool) {
		queried = append(queried, name)
		return "", false
	})

	// Assert
	if got := slices.Sorted(slices.Values(queried)); !slices.Equal(got, documented) {
		t.Errorf("variables looked up = %v, want the documented %v", got, documented)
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

func TestEveryCommandHasATimeoutWhateverKeaTimeoutSays(t *testing.T) {
	// A zero or negative --kea-timeout stands for the default longest scrape,
	// and so does the Kea client's timeout: http.Client reads zero as no
	// limit, which would let a command outlast every scrape.
	for _, value := range []string{"0", "-1s"} {
		t.Run(value, func(t *testing.T) {
			// Arrange
			_, opts := parsedOptions(t, "--kea-timeout="+value)

			// Act
			settings, err := opts.keaSettings(filesOf(nil))

			// Assert
			if err != nil {
				t.Fatalf("keaSettings: %v", err)
			}
			if settings.Timeout != defaultScrapeTimeout {
				t.Errorf("Timeout = %v, want %v", settings.Timeout, defaultScrapeTimeout)
			}
		})
	}
}

func TestCollectOptionsCarryWhatTheLeaseFlagsSay(t *testing.T) {
	// The round runner is built from these options alone, so a lease flag
	// lost on the way is one the command line accepts and the exporter then
	// ignores; with none set, the lease export is off at its defaults.
	tests := []struct {
		name         string
		args         []string
		wantExport   string
		wantInterval time.Duration
		wantPageSize uint32
	}{
		{"the defaults", nil, "off", 5 * time.Minute, 1000},
		{"every lease flag", []string{"--lease-export=all", "--lease-refresh-interval=2m", "--lease-page-size=2500"},
			"all", 2 * time.Minute, 2500},
		{"the active export", []string{"--lease-export=active"}, "active", 5 * time.Minute, 1000},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			_, opts := parsedOptions(t, testCase.args...)

			// Act
			options, err := opts.collectOptions()

			// Assert
			export, _ := options.Leases.Export.MarshalText()
			if err != nil || string(export) != testCase.wantExport ||
				options.Leases.RefreshInterval != testCase.wantInterval || options.Leases.PageSize != testCase.wantPageSize {
				t.Errorf("collectOptions = %s %+v, %v; want %s, %v, %d", export, options.Leases, err,
					testCase.wantExport, testCase.wantInterval, testCase.wantPageSize)
			}
		})
	}
}

func TestCollectOptionsCarryWhatTheSubnetFlagsSay(t *testing.T) {
	// The round runner is built from these options alone, so a subnet flag
	// lost on the way is one the command line accepts and the exporter then
	// ignores; with none set, the subnet export is off, refreshed every five
	// minutes once turned on, with no user-context.
	tests := []struct {
		name         string
		args         []string
		wantExport   bool
		wantInterval time.Duration
		wantKeys     []string
	}{
		{"the defaults", nil, false, 5 * time.Minute, nil},
		{"every subnet flag", []string{"--subnet-info", "--subnet-info-labels=site, vlan", "--subnet-info-refresh-interval=2m"},
			true, 2 * time.Minute, []string{"site", "vlan"}},
		{"the export turned off by value", []string{"--subnet-info=false"}, false, 5 * time.Minute, nil},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			_, opts := parsedOptions(t, testCase.args...)

			// Act
			options, err := opts.collectOptions()

			// Assert
			subnets := options.Subnets
			if err != nil || subnets.Export != testCase.wantExport || subnets.RefreshInterval != testCase.wantInterval ||
				!slices.Equal(subnets.ContextKeys, testCase.wantKeys) {
				t.Errorf("collectOptions = %+v, %v; want %v, %v, %q", subnets, err,
					testCase.wantExport, testCase.wantInterval, testCase.wantKeys)
			}
		})
	}
}

func TestCollectOptionsCarryWhatTheZerosFlagSays(t *testing.T) {
	// The round runner is built from these options alone, so a flag lost
	// on the way is one the command line accepts and the exporter then
	// ignores; with none set, a configured subnet's allocation failures are
	// exported at 0 until Kea counts one.
	tests := []struct {
		name     string
		args     []string
		wantOmit bool
	}{
		{"the default", nil, false},
		{"turned off", []string{"--allocation-failure-zeros=false"}, true},
		{"turned on by value", []string{"--allocation-failure-zeros=true"}, false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			_, opts := parsedOptions(t, testCase.args...)

			// Act
			options, err := opts.collectOptions()

			// Assert
			if err != nil || options.Statistics.OmitAllocationFailureZeros != testCase.wantOmit {
				t.Errorf("collectOptions = %+v, %v; want OmitAllocationFailureZeros %v", options.Statistics, err, testCase.wantOmit)
			}
		})
	}
}

func TestCollectOptionsCarryWhatThePoolStatisticsFlagSays(t *testing.T) {
	// The round runner is built from these options alone, so a flag lost
	// on the way is one the command line accepts and the exporter then
	// ignores; with none set, no statistic of a subnet's pools is exported.
	tests := []struct {
		name       string
		args       []string
		wantExport bool
	}{
		{"the default", nil, false},
		{"turned on", []string{"--pool-statistics"}, true},
		{"turned off by value", []string{"--pool-statistics=false"}, false},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			_, opts := parsedOptions(t, testCase.args...)

			// Act
			options, err := opts.collectOptions()

			// Assert
			if err != nil || options.Statistics.ExportPools != testCase.wantExport {
				t.Errorf("collectOptions = %+v, %v; want ExportPools %v", options.Statistics, err, testCase.wantExport)
			}
		})
	}
}

func TestTheEnvironmentTurnsThePoolStatisticsOn(t *testing.T) {
	// A container is configured by its environment, so the flag is read
	// from its variable as the documented table says.

	// Arrange
	flags, opts := parsedOptions(t)
	env := envOf(map[string]string{"POOL_STATISTICS": "true"})

	// Act
	problems := applyEnv(flags, env)

	// Assert
	if len(problems) != 0 || !opts.poolStatistics {
		t.Errorf("problems %v, pool-statistics %v; want none, true", problems, opts.poolStatistics)
	}
}

func TestTheEnvironmentTurnsTheZerosOff(t *testing.T) {
	// A container is configured by its environment, so the flag is read
	// from its variable as the documented table says.

	// Arrange
	flags, opts := parsedOptions(t)
	env := envOf(map[string]string{"ALLOCATION_FAILURE_ZEROS": "false"})

	// Act
	problems := applyEnv(flags, env)

	// Assert
	if len(problems) != 0 || opts.allocationFailureZeros {
		t.Errorf("problems %v, allocation-failure-zeros %v; want none, false", problems, opts.allocationFailureZeros)
	}
}

func TestTheEnvironmentSetsTheSubnetExport(t *testing.T) {
	// A container is configured by its environment, so each subnet flag is
	// read from its variable as the documented table says, the keys split
	// as on the command line.

	// Arrange
	flags, opts := parsedOptions(t)
	env := envOf(map[string]string{
		"SUBNET_INFO":                  "true",
		"SUBNET_INFO_LABELS":           "site,vlan",
		"SUBNET_INFO_REFRESH_INTERVAL": "90s",
	})

	// Act
	problems := applyEnv(flags, env)

	// Assert
	if len(problems) != 0 {
		t.Errorf("problems = %v, want none", problems)
	}
	if !opts.subnetInfo || !slices.Equal(opts.subnetInfoLabels, []string{"site", "vlan"}) ||
		opts.subnetInfoRefreshInterval != 90*time.Second {
		t.Errorf("subnet-info %v, labels %q, interval %v; want true, [site vlan], 1m30s",
			opts.subnetInfo, opts.subnetInfoLabels, opts.subnetInfoRefreshInterval)
	}
}

func TestTheLeaseHookNamedIsTheOneTheCompatibilityKeaLoads(t *testing.T) {
	// --help and the error of a Kea without the hook name the hook the lease
	// export needs; the compatibility check's Kea loads it and answers
	// lease4-get-page, so its configuration holds the name that works.

	// Arrange
	config, err := os.ReadFile("testdata/kea-dhcp4.json")
	if err != nil {
		t.Fatalf("read the compatibility check's Kea configuration: %v", err)
	}
	var kea struct {
		Dhcp4 struct {
			HooksLibraries []struct {
				Library string `json:"library"`
			} `json:"hooks-libraries"`
		} `json:"Dhcp4"`
	}

	// Act
	err = json.Unmarshal(config, &kea)

	// Assert
	if err != nil {
		t.Fatalf("decode the compatibility check's Kea configuration: %v", err)
	}
	var loaded []string
	for _, hook := range kea.Dhcp4.HooksLibraries {
		loaded = append(loaded, hook.Library)
	}
	if !slices.Contains(loaded, collect.LeaseCommandsHook) {
		t.Errorf("the lease export names %q, but the compatibility check's Kea loads %v", collect.LeaseCommandsHook, loaded)
	}
}

func TestCollectOptionsRefuseWhatTheOptionalExportsCannotRunWith(t *testing.T) {
	// A refresh interval that is no time at all, or pages smaller than the
	// cache can merge cheaply, stop the exporter at start, where the error
	// names the flag. With several refused, the first is named, the lease
	// refresh interval's, then the lease page size's, then the subnet
	// refresh interval's, so the same command line always gives the same
	// error. Each is refused with its export off too, as the lease settings
	// are with the lease export off.
	tests := []struct {
		name string
		args []string
		want error
	}{
		{"no refresh interval", []string{"--lease-refresh-interval=0s"}, errLeaseRefreshInterval},
		{"a negative refresh interval", []string{"--lease-refresh-interval=-1m"}, errLeaseRefreshInterval},
		{"pages below the minimum", []string{"--lease-page-size=999"}, errLeasePageSize},
		{"no subnet refresh interval", []string{"--subnet-info", "--subnet-info-refresh-interval=0s"}, errSubnetInfoRefreshInterval},
		{"a negative subnet refresh interval", []string{"--subnet-info-refresh-interval=-1m"}, errSubnetInfoRefreshInterval},
		{"every one refused", []string{"--lease-refresh-interval=0s", "--lease-page-size=999", "--subnet-info-refresh-interval=0s"},
			errLeaseRefreshInterval},
		{"the page size and the subnet interval refused", []string{"--lease-page-size=999", "--subnet-info-refresh-interval=0s"},
			errLeasePageSize},
		{"the lease and subnet intervals refused", []string{"--lease-refresh-interval=0s", "--subnet-info-refresh-interval=0s"},
			errLeaseRefreshInterval},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			_, opts := parsedOptions(t, testCase.args...)

			// Act
			_, err := opts.collectOptions()

			// Assert
			if !errors.Is(err, testCase.want) {
				t.Errorf("collectOptions error = %v, want %v", err, testCase.want)
			}
		})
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
		{"an unusable URL", []string{"--kea-url=" + sentinelPassword, "--kea-user=exporter", "--kea-service=dhcp6"}, errURLNotHTTP},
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

func TestTheOptionsNameOneKeaOrTheTargetsOfAFile(t *testing.T) {
	// The exporter serves the Kea of the --kea-* flags at /metrics, or each
	// target of the file at /probe, never both: a setting for one beside the
	// other would do nothing. Each target's commands get the same longest
	// time a scrape may take.

	// Arrange
	_, one := parsedOptions(t, "--kea-url=http://kea.test:8001/")
	_, several := parsedOptions(t, "--targets-file="+targetsPath, "--kea-timeout=3s")

	// Act
	single, noTargets, singleErr := one.keas(filesOf(nil))
	noSingle, targets, targetsErr := several.keas(filesOf(twoTargets()))

	// Assert
	if singleErr != nil || single == nil || single.URL.Host != "kea.test:8001" || noTargets != nil {
		t.Errorf("--kea-url gives %+v, targets %+v, %v; want its Kea alone", single, noTargets, singleErr)
	}
	if targetsErr != nil || noSingle != nil || len(targets) != 2 {
		t.Fatalf("--targets-file gives %+v, targets %+v, %v; want two targets alone", noSingle, targets, targetsErr)
	}
	for i, want := range []struct{ name, host string }{{"kea1", "kea1.test:8001"}, {"kea2", "kea2.test:8001"}} {
		got := targets[i]
		if string(got.name) != want.name || got.settings.URL.Host != want.host || got.settings.Timeout != 3*time.Second {
			t.Errorf("target %d is %s at %s with a timeout of %v, want %s at %s with 3s",
				i, got.name, got.settings.URL.Host, got.settings.Timeout, want.name, want.host)
		}
	}
}

func TestEveryFlagOfOneKeaIsKnownAsOne(t *testing.T) {
	// A flag of one Kea that singleKeaFlags does not list would be ignored in
	// silence beside a targets file, so a new --kea-* flag has to be listed,
	// or named here as one that holds for every target.

	// Arrange
	forEveryTarget := []string{"kea-timeout"}
	flags, _ := parsedOptions(t)
	var want []string

	// Act: the flags are listed in lexicographical order.
	flags.VisitAll(func(defined *flag.Flag) {
		if strings.HasPrefix(defined.Name, "kea-") && !slices.Contains(forEveryTarget, defined.Name) {
			want = append(want, defined.Name)
		}
	})

	// Assert
	if !slices.Equal(singleKeaFlags, want) {
		t.Errorf("singleKeaFlags = %q, want %q", singleKeaFlags, want)
	}
}

func TestAFlagOfOneKeaBesideATargetsFileIsRefused(t *testing.T) {
	// A password or a URL that is set and does nothing is worse than a
	// refusal, wherever it is set; the refusal names the flag alone.
	// --kea-timeout holds for every target, so it is not one of them.
	tests := []struct {
		flag  string
		value string
	}{
		{"kea-password", sentinelPassword},
		{"kea-password-file", "/run/secrets/" + sentinelPassword},
		{"kea-service", "dhcp4"},
		{"kea-url", "http://admin:" + sentinelPassword + "@kea.test/"},
		{"kea-user", "exporter"},
	}
	for _, testCase := range tests {
		for _, source := range []string{"flag", "environment"} {
			t.Run(testCase.flag+" from the "+source, func(t *testing.T) {
				// Arrange
				args := []string{"--targets-file=" + targetsPath}
				env := map[string]string{}
				if source == "flag" {
					args = append(args, "--"+testCase.flag+"="+testCase.value)
				} else {
					env[envName(testCase.flag)] = testCase.value
				}
				flags, opts := parsedOptions(t, args...)
				applyEnv(flags, envOf(env))
				want := "--" + testCase.flag + " cannot be set together with --targets-file, which lists every Kea"

				// Act
				_, _, err := opts.keas(filesOf(twoTargets()))

				// Assert
				if !errors.Is(err, errSingleKeaWithTargets) || err.Error() != want {
					t.Errorf("keas failed with %v, want %s", err, want)
				}
			})
		}
	}
}

func TestATargetsFileTheExporterCannotUseIsNamedByItsFlag(t *testing.T) {
	// The refusal says which setting is wrong, and which target in the file,
	// but not where the file is: a password may be set where its path
	// belongs.
	tests := []struct {
		name string
		path string
		is   error
		want string
	}{
		{"a file that is not there", "/" + sentinelPassword, fs.ErrNotExist, "read --targets-file: file does not exist"},
		{"a file with no targets", "/empty", errNoTargets, "--targets-file: no target is listed"},
		{"a target without a URL", "/no-url", errTargetWithoutURL, "--targets-file: target kea2: url is missing"},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			// Arrange
			readFile := filesOf(map[string]string{
				"/empty":  "",
				"/no-url": "targets:\n  kea2:\n  kea1:\n    url: http://kea1.test/\n",
			})
			_, opts := parsedOptions(t, "--targets-file="+testCase.path)

			// Act
			_, _, err := opts.keas(readFile)

			// Assert
			if !errors.Is(err, testCase.is) || err.Error() != testCase.want {
				t.Errorf("keas failed with %v, want %s", err, testCase.want)
			}
		})
	}
}

func TestFlagHelpStatesWhatTheCodeUses(t *testing.T) {
	// --help is where a deployment learns which header the scrape limit
	// comes from and which service is implemented, so the help must follow
	// the code.
	tests := []struct {
		flag string
		want string
	}{
		{"kea-timeout", scrapeTimeoutHeader},
		{"kea-service", "Only " + supportedService + " is implemented"},
		{"subnet-info", collect.SubnetCommandsHook},
	}
	for _, testCase := range tests {
		t.Run(testCase.flag, func(t *testing.T) {
			// Arrange
			flags, _ := defineFlags("test", io.Discard)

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
