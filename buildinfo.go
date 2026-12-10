package main

// The identity of the running binary, version, revision and Go version, and
// how it is reported: the line --version prints and kea_exporter_build_info.
//
// One reason to change: the identity a build reports.

import (
	"fmt"
	"runtime"
	"runtime/debug"

	"github.com/prometheus/client_golang/prometheus"
)

// Set at build time with -X main.version / -X main.revision. Both are empty
// or "dev" for a plain `go build`, which falls back to the VCS data Go stamps
// into the build info. The image build cannot use that fallback, because
// .dockerignore keeps .git out of the build context.
var (
	version  = "dev"
	revision = ""
)

// buildID is the resolved identity of this binary.
type buildID struct{ version, revision, goVersion string }

// versionLine is the binary's identity on one line: name, version, revision
// and Go version.
func (id buildID) versionLine() string {
	return fmt.Sprintf("kea-prom-exporter %s (revision %s, %s)", id.version, id.revision, id.goVersion)
}

// exporterNamespace prefixes the metric families that describe the exporter
// rather than Kea.
const exporterNamespace = "kea_exporter"

// buildInfoGauge is kea_exporter_build_info for id.
func buildInfoGauge(id buildID) prometheus.Collector {
	return prometheus.NewGaugeFunc(prometheus.GaugeOpts{
		Name: exporterNamespace + "_build_info",
		Help: "Build identity of the running exporter (info-metric; value always 1).",
		ConstLabels: prometheus.Labels{
			"version":   id.version,
			"revision":  id.revision,
			"goversion": id.goVersion,
		},
	}, func() float64 { return 1 })
}

// buildSource is where the identity of a binary comes from: the version and
// revision injected at build time, and the build info Go stamped into it.
type buildSource struct {
	version, revision string
	readInfo          func() (*debug.BuildInfo, bool)
}

// resolve reads the build info and resolves the identity from it and the
// injected version and revision.
func (s buildSource) resolve() buildID {
	info, ok := s.readInfo()
	return resolveFrom(s.version, s.revision, info, ok)
}

// resolveFrom resolves the identity from the injected version and revision
// and the build info Go stamped into the binary.
func resolveFrom(injectedVersion, injectedRevision string, info *debug.BuildInfo, ok bool) buildID {
	id := buildID{version: injectedVersion, revision: injectedRevision, goVersion: runtime.Version()}

	// Both fields get a placeholder rather than being left empty: an empty
	// label value reads as "not built yet" rather than "not recorded", and an
	// empty VERSION build-arg is reachable (a workflow_dispatch release run
	// produces no semver output).
	if id.version == "" {
		id.version = "dev"
	}

	if ok && info.GoVersion != "" {
		id.goVersion = info.GoVersion
	}
	if id.revision != "" {
		// An injected revision is taken at face value. The image build has no
		// .git, so the -dirty suffix below is unavailable on that path.
		return id
	}

	id.revision = "unknown"
	if !ok {
		return id
	}
	var dirty bool
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			id.revision = setting.Value
		case "vcs.modified":
			dirty = setting.Value == "true"
		}
	}
	if dirty && id.revision != "unknown" {
		// A dirty build is not the commit it claims to be, and silently
		// reporting the clean SHA is how "but that fix is deployed" happens.
		id.revision += "-dirty"
	}
	return id
}
