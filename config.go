package main

// The configuration surface: every flag, its environment equivalent, and
// which settings are refused.
//
// One reason to change: a knob is added, renamed or refused, or its
// precedence changes. Where the Kea credential comes from is in
// credentials.go, what makes a --kea-url usable is in control_url.go, and the
// logger the options configure is in logging.go.

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"slices"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/kea"
)

// supportedService is the only Kea service the exporter implements.
const supportedService = "dhcp4"

// options holds what the flags parsed to.
type options struct {
	showVersion     bool
	listen          string
	keaURL          controlURL
	keaUser         string
	keaPasswordFile passwordFile
	keaPassword     kea.Password
	keaTimeout      time.Duration
	keaService      string
	logLevel        string
	logFormat       string
}

// defineFlags registers every flag on a new FlagSet called name, which is the
// program name its usage message starts with, and returns it with the
// options the flags parse into. Usage is written to output, and commands is
// how many control commands a scrape sends, which the --kea-timeout help
// counts the scrape budget in. --kea-password, and a password in --kea-url,
// are held as a kea.Password from the moment they are read, and
// --kea-password-file as a passwordFile, and none of these flags' values
// prints a password or its path, so nothing that prints a flag's value can
// print one.
func defineFlags(name string, output io.Writer, commands int) (*flag.FlagSet, *options) {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(output)
	opts := &options{}
	flags.BoolVar(&opts.showVersion, "version", false, "Print version information and exit.")
	flags.StringVar(&opts.listen, "listen", ":9547", "Prometheus metrics listen address.")
	_ = opts.keaURL.Set("http://127.0.0.1:8001/")
	flags.Var(&opts.keaURL, "kea-url", "Kea HTTP control socket `URL`.")
	flags.StringVar(&opts.keaUser, "kea-user", "", "Kea HTTP basic auth user. Empty disables auth.")
	flags.Func("kea-password-file", "Path to a `file` containing the Kea HTTP basic auth password. Takes precedence over --kea-password.", func(path string) error {
		opts.keaPasswordFile = newPasswordFile(path)
		return nil
	})
	flags.Func("kea-password", "Kea HTTP basic auth `password`. Prefer --kea-password-file for production.", func(value string) error {
		opts.keaPassword = kea.NewPassword(value)
		return nil
	})
	flags.DurationVar(&opts.keaTimeout, "kea-timeout", kea.DefaultTimeout, fmt.Sprintf("Per-request Kea API timeout. Each control command is bounded separately, so budget %d of these under Prometheus's scrape_timeout.", commands))
	flags.StringVar(&opts.keaService, "kea-service", supportedService, "Kea service name to scrape. Only "+supportedService+" is implemented.")
	flags.StringVar(&opts.logLevel, "log-level", "info", "Log level: debug, info, warn or error.")
	flags.StringVar(&opts.logFormat, "log-format", "text", "Log format: text or json.")
	return flags, opts
}

// keaSettings is the Kea part of the options: the URL --kea-url gives, the
// credentials as credentials resolves them, with readFile reading the
// password file, and the service and timeout. Settings the exporter cannot
// run with are refused, with the first problem found: the URL's, the
// credentials', or the service's.
func (o *options) keaSettings(readFile func(string) ([]byte, error)) (kea.Settings, error) {
	if o.keaURL.problem != nil {
		return kea.Settings{}, o.keaURL.problem
	}
	user, password, err := o.credentials(readFile)
	if err != nil {
		return kea.Settings{}, err
	}
	settings := kea.Settings{
		URL:      o.keaURL.target,
		User:     user,
		Password: password,
		Service:  o.keaService,
		Timeout:  o.keaTimeout,
	}
	if err := refuseUnsupportedService(settings.Service); err != nil {
		return kea.Settings{}, err
	}
	return settings, nil
}

// envForFlag maps each flag to the environment variable that can set it.
// Every flag that configures the running exporter is settable this way.
// Meta-flags that exit immediately, such as --version, are deliberately
// absent.
var envForFlag = map[string]string{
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

// applyEnv fills in flags the command line did not set, from the environment.
// It runs after the flags are parsed rather than seeding their defaults, so
// an explicit flag still wins, and so a rejected value is an ordinary error
// returned to a caller that can log it: a value rejected while the flags are
// registered would have nowhere to go.
func applyEnv(flags *flag.FlagSet, lookup func(string) (string, bool)) []error {
	explicit := map[string]bool{}
	flags.Visit(func(visited *flag.Flag) { explicit[visited.Name] = true })

	var problems []error
	// Sorted so the diagnostics are stable rather than map-ordered.
	for _, name := range slices.Sorted(maps.Keys(envForFlag)) {
		if explicit[name] {
			continue
		}
		env := envForFlag[name]
		value, ok := lookup(env)
		if !ok || value == "" {
			continue
		}
		// Snapshot first: flag.Value implementations assign before returning a
		// parse error (durationValue.Set does `*d = durationValue(v)`
		// unconditionally), so a rejected value would leave the flag zeroed
		// rather than at the value the problem reports it is keeping.
		previous := flags.Lookup(name).Value.String()
		if err := flags.Set(name, value); err != nil {
			// Neither the value nor the flag's error is quoted: either may
			// hold a password set in the wrong variable.
			problems = append(problems, fmt.Errorf("%s is not a valid --%s, keeping %s", env, name, previous))
			if restoreErr := flags.Set(name, previous); restoreErr != nil {
				problems = append(problems, fmt.Errorf("could not restore --%s to %s: %w", name, previous, restoreErr))
			}
		}
	}
	return problems
}

// errUnsupportedService refuses a --kea-service the exporter does not
// implement, without quoting it.
var errUnsupportedService = errors.New("unsupported --kea-service; only " + supportedService + " is implemented")

// refuseUnsupportedService is errUnsupportedService for a service other than
// the one the exporter implements, and nil for that one.
func refuseUnsupportedService(service string) error {
	// Without this, --kea-service=dhcp6 returns a valid response whose every
	// key is unmapped: an empty metric set under a kea_dhcp4_ namespace,
	// reported as kea_up 1.
	if service != supportedService {
		return errUnsupportedService
	}
	return nil
}
