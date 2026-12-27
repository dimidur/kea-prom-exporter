package main

// The configuration surface: every flag, its environment equivalent, and
// which settings are refused.
//
// One reason to change: a knob is added, renamed or refused, or its
// precedence changes. Where the Kea credential comes from is in
// credentials.go, what makes its URL usable is in control_url.go, what
// each flag value type accepts is in that type's own file, and the logger
// the options configure is in logging.go.

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/dimidur/kea-prom-exporter/internal/collect"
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
	keaPasswordFile secretPath
	keaPassword     kea.Password
	keaTimeout      time.Duration
	scrapeOffset    time.Duration
	keaService      string
	logLevel        string
	logFormat       string

	leaseExport          collect.LeaseExport
	leaseRefreshInterval time.Duration
	leasePageSize        uint32

	subnetInfo                bool
	subnetInfoLabels          []string
	subnetInfoRefreshInterval time.Duration

	allocationFailureZeros bool
	poolStatistics         bool
}

// defaultSubnetInfoRefreshInterval is how long after one read of Kea's
// subnet identity the next is due, by default. Kea answers config-hash-get
// in about 50 ms at 10,000 host reservations.
const defaultSubnetInfoRefreshInterval = 5 * time.Minute

// The lease export's defaults: a read of Kea's whole lease table every five
// minutes, in pages of 1000 leases, which Kea answers in about 10 ms each at
// 50,000 leases.
const (
	defaultLeaseRefreshInterval = 5 * time.Minute
	defaultLeasePageSize        = 1000
)

// defineFlags registers every flag on a new FlagSet called name, which is the
// program name its usage message starts with, and returns it with the
// options the flags parse into. Usage is written to output. --kea-password,
// and a password in --kea-url, are held as a kea.Password from the moment
// they are read, and --kea-password-file as a secretPath, and none of these
// flags' values prints a password or its path, so nothing that prints a
// flag's value can print one.
func defineFlags(name string, output io.Writer) (*flag.FlagSet, *options) {
	flags := flag.NewFlagSet(name, flag.ContinueOnError)
	flags.SetOutput(output)
	opts := &options{}
	flags.BoolVar(&opts.showVersion, "version", false, "Print version information and exit.")
	flags.StringVar(&opts.listen, "listen", ":9547", "Prometheus metrics listen address.")
	_ = opts.keaURL.Set("http://127.0.0.1:8001/")
	flags.Var(&opts.keaURL, "kea-url", "Kea HTTP control socket `URL`.")
	flags.StringVar(&opts.keaUser, "kea-user", "", "Kea HTTP basic auth user. Empty disables auth.")
	flags.Func("kea-password-file", "Path to a `file` containing the Kea HTTP basic auth password. Takes precedence over --kea-password.", func(path string) error {
		opts.keaPasswordFile = newSecretPath(path)
		return nil
	})
	flags.Func("kea-password", "Kea HTTP basic auth `password`. Prefer --kea-password-file for production.", func(value string) error {
		opts.keaPassword = kea.NewPassword(value)
		return nil
	})
	opts.keaTimeout = defaultScrapeTimeout
	flags.Var((*duration)(&opts.keaTimeout), "kea-timeout", "Longest a whole scrape may take, as a `duration`. Prometheus's scrape timeout ("+scrapeTimeoutHeader+") less --scrape-timeout-offset takes its place when shorter.")
	opts.scrapeOffset = defaultScrapeOffset
	flags.Var((*duration)(&opts.scrapeOffset), "scrape-timeout-offset", "Taken off Prometheus's scrape timeout to leave time to answer, as a `duration`.")
	flags.StringVar(&opts.keaService, "kea-service", supportedService, "Kea service name to scrape. Only "+supportedService+" is implemented.")
	flags.StringVar(&opts.logLevel, "log-level", "info", "Log level: debug, info, warn or error.")
	flags.StringVar(&opts.logFormat, "log-format", "text", "Log format: text or json.")
	flags.TextVar(&opts.leaseExport, "lease-export", opts.leaseExport,
		"Which of Kea's leases are exported, one series each, one of: "+strings.Join(collect.LeaseExportNames(), ", ")+
			". Exporting any needs Kea's "+collect.LeaseCommandsHook+" hook.")
	opts.leaseRefreshInterval = defaultLeaseRefreshInterval
	flags.Var((*duration)(&opts.leaseRefreshInterval), "lease-refresh-interval",
		"How long reading Kea's whole lease table once is spread over, as a `duration`.")
	opts.leasePageSize = defaultLeasePageSize
	flags.Var((*count)(&opts.leasePageSize), "lease-page-size",
		fmt.Sprintf("Leases each lease4-get-page asks Kea for, at least %d.", collect.MinLeasePageSize))
	flags.Var((*toggle)(&opts.subnetInfo), "subnet-info",
		"Export kea_dhcp4_subnet_info, each subnet's identity, read from Kea and cached. Without Kea's "+
			collect.SubnetCommandsHook+" hook it is read from Kea's whole configuration, secrets included.")
	flags.Var((*keyList)(&opts.subnetInfoLabels), "subnet-info-labels",
		"User-context `keys`, separated by commas, each exported on kea_dhcp4_subnet_info as a label "+
			"named context_ followed by the key.")
	opts.subnetInfoRefreshInterval = defaultSubnetInfoRefreshInterval
	flags.Var((*duration)(&opts.subnetInfoRefreshInterval), "subnet-info-refresh-interval",
		"How long after reading Kea's subnet identity it is read again, as a `duration`.")
	opts.allocationFailureZeros = true
	flags.Var((*toggle)(&opts.allocationFailureZeros), "allocation-failure-zeros",
		"Export 0 for each scope and cause of a configured subnet's allocation failures until Kea counts a failure under it; false leaves it out until then.")
	flags.Var((*toggle)(&opts.poolStatistics), "pool-statistics",
		"Export the statistics of each subnet's pools, by pool-id, as families of their own beside the subnet's.")
	return flags, opts
}

// Why the optional exports' settings are refused, without quoting them.
var (
	errLeaseRefreshInterval      = errors.New("--lease-refresh-interval must be more than 0")
	errLeasePageSize             = fmt.Errorf("--lease-page-size must be at least %d", collect.MinLeasePageSize)
	errSubnetInfoRefreshInterval = errors.New("--subnet-info-refresh-interval must be more than 0")
)

// collectOptions is the collect part of the options: the lease export, the
// subnet identity export and the statistics' zeros as their flags set them.
// Settings the exporter cannot run with are refused, with the first problem
// found.
func (o *options) collectOptions() (collect.Options, error) {
	if o.leaseRefreshInterval <= 0 {
		return collect.Options{}, errLeaseRefreshInterval
	}
	if o.leasePageSize < collect.MinLeasePageSize {
		return collect.Options{}, errLeasePageSize
	}
	if o.subnetInfoRefreshInterval <= 0 {
		return collect.Options{}, errSubnetInfoRefreshInterval
	}
	return collect.Options{
		Leases: collect.LeaseOptions{
			Export:          o.leaseExport,
			RefreshInterval: o.leaseRefreshInterval,
			PageSize:        o.leasePageSize,
		},
		Subnets: collect.SubnetOptions{
			Export:          o.subnetInfo,
			RefreshInterval: o.subnetInfoRefreshInterval,
			ContextKeys:     o.subnetInfoLabels,
		},
		Statistics: collect.StatisticsOptions{
			OmitAllocationFailureZeros: !o.allocationFailureZeros,
			ExportPools:                o.poolStatistics,
		},
	}, nil
}

// scrapeTimeouts chooses each scrape's time limit from --kea-timeout and
// --scrape-timeout-offset.
func (o *options) scrapeTimeouts() scrapeTimeouts {
	return newScrapeTimeouts(o.keaTimeout, o.scrapeOffset)
}

// keaSettings is the Kea part of the options: the URL --kea-url gives, the
// credentials as credentials resolves them, with readFile reading the
// password file, the service, and the longest a scrape may take as the
// longest one command may. Settings the exporter cannot run with are refused,
// with the first problem found: the URL's, the credentials', or the
// service's.
func (o *options) keaSettings(readFile func(string) ([]byte, error)) (kea.Settings, error) {
	if o.keaURL.problem != nil {
		return kea.Settings{}, fmt.Errorf("--kea-url %w", o.keaURL.problem)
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
		Timeout:  o.scrapeTimeouts().longest,
	}
	if err := refuseUnsupportedService(settings.Service); err != nil {
		return kea.Settings{}, err
	}
	return settings, nil
}

// noEnv holds the flags no environment variable sets: meta-flags that exit
// immediately and configure nothing. Every other flag has a variable.
var noEnv = map[string]bool{"version": true}

// envName is the environment variable that sets the flag called name: the
// name in upper case, with each "-" as "_".
func envName(name string) string {
	return strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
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
	// VisitAll walks the flags in lexicographical order, so the diagnostics
	// come in a stable order.
	flags.VisitAll(func(defined *flag.Flag) {
		name := defined.Name
		if explicit[name] || noEnv[name] {
			return
		}
		env := envName(name)
		value, ok := lookup(env)
		if !ok || value == "" {
			return
		}
		// Every flag a variable sets leaves its value unchanged when it
		// rejects one, so the value it shows afterwards is the one it keeps.
		if err := flags.Set(name, value); err != nil {
			// Neither the value nor the flag's error is quoted: either may
			// hold a password set in the wrong variable.
			problems = append(problems, fmt.Errorf("%s is not a valid --%s, keeping %s", env, name, defined.Value.String()))
		}
	})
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
