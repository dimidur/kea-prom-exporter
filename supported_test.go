package main

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// Tests that every Kea the compatibility check runs, and every one README
// names as tested, is read by the Renovate manager that moves it.

// keaBadge matches a shields.io badge in README whose URL mentions Kea.
var keaBadge = regexp.MustCompile(`img\.shields\.io/badge/[^)\s]*Kea[^)\s]*`)

// keaImage matches a Kea image reference in compat.yml.
var keaImage = regexp.MustCompile(`[a-z0-9./-]+/kea-dhcp4:[^\s]+`)

// keaManager is a Renovate custom manager that moves a Kea image: the image,
// and the patterns it reads the image's version with.
type keaManager struct {
	image    string
	patterns []*regexp.Regexp
}

// keaManagers are the custom managers in renovate.json that move a Kea image.
func keaManagers(t *testing.T) []keaManager {
	t.Helper()
	raw := readFile(t, ".github/renovate.json")
	var config struct {
		CustomManagers []struct {
			DepNameTemplate string   `json:"depNameTemplate"`
			MatchStrings    []string `json:"matchStrings"`
		} `json:"customManagers"`
	}
	if err := json.Unmarshal(raw, &config); err != nil {
		t.Fatalf("parse renovate.json: %v", err)
	}
	var managers []keaManager
	for _, manager := range config.CustomManagers {
		if !strings.HasSuffix(manager.DepNameTemplate, "/kea-dhcp4") {
			continue
		}
		found := keaManager{image: manager.DepNameTemplate}
		for _, source := range manager.MatchStrings {
			pattern, err := regexp.Compile(source)
			if err != nil {
				t.Fatalf("Renovate pattern `%s`: %v", source, err)
			}
			found.patterns = append(found.patterns, pattern)
		}
		managers = append(managers, found)
	}
	if len(managers) == 0 {
		t.Fatal("renovate.json has no custom manager for a Kea image")
	}
	return managers
}

// versionsPerPattern is, for each pattern, the versions it reads from content.
func versionsPerPattern(content []byte, patterns []*regexp.Regexp) [][]string {
	versions := make([][]string, len(patterns))
	for i, pattern := range patterns {
		for _, match := range pattern.FindAllSubmatch(content, -1) {
			versions[i] = append(versions[i], string(match[pattern.SubexpIndex("currentValue")]))
		}
	}
	return versions
}

func TestREADMENamesTheTestedKea(t *testing.T) {
	// Every place README names a tested version has to name the one the
	// check runs, and has to stay readable by the Renovate manager that moves
	// them together. A hand edit to one alone, or one that manager cannot
	// read, would leave README claiming a version nothing checks. Per Kea
	// image, the pattern that reads compat.yml is the pin, and every other
	// pattern has to read README.

	// Arrange
	managers := keaManagers(t)
	workflow := readFile(t, ".github/workflows/compat.yml")
	readme := readFile(t, "README.md")

	for _, manager := range managers {
		t.Run(manager.image, func(t *testing.T) {
			// Act
			inWorkflow := versionsPerPattern(workflow, manager.patterns)
			inREADME := versionsPerPattern(readme, manager.patterns)

			// Assert
			pinPattern, pinned := -1, ""
			var reading []string
			for i, versions := range inWorkflow {
				if len(versions) > 0 {
					reading = append(reading, "`"+manager.patterns[i].String()+"`")
					pinPattern, pinned = i, versions[0]
				}
			}
			if len(reading) != 1 || len(inWorkflow[pinPattern]) != 1 {
				if len(reading) == 0 {
					reading = []string{"none"}
				}
				t.Fatalf("Renovate has to read exactly one version of %s in compat.yml; patterns reading it: %s",
					manager.image, strings.Join(reading, ", "))
			}
			if len(manager.patterns) < 2 {
				t.Fatalf("renovate.json has no pattern for %s in README, so Renovate never moves its tested version", manager.image)
			}
			for i, versions := range inREADME {
				if i == pinPattern {
					continue
				}
				stale := slices.ContainsFunc(versions, func(version string) bool { return version != pinned })
				if len(versions) == 0 || stale {
					t.Errorf("README, where Renovate reads `%s`: names %q, want only %q, the version compat.yml pins",
						manager.patterns[i], versions, pinned)
				}
			}
		})
	}
}

func TestEveryKeaThatREADMEOrCompatNamesIsReadByRenovate(t *testing.T) {
	// A Kea badge in README, or a Kea image compat.yml runs, that no Renovate
	// pattern reads would go stale while the rest moves.

	// Arrange
	var patterns []*regexp.Regexp
	for _, manager := range keaManagers(t) {
		patterns = append(patterns, manager.patterns...)
	}
	readsIt := func(text string) bool {
		return slices.ContainsFunc(patterns, func(pattern *regexp.Regexp) bool { return pattern.MatchString(text) })
	}

	// Act
	badges := keaBadge.FindAllString(string(readFile(t, "README.md")), -1)
	images := keaImage.FindAllString(string(readFile(t, ".github/workflows/compat.yml")), -1)

	// Assert
	if len(badges) == 0 || len(images) == 0 {
		t.Fatalf("found %d Kea badges in README and %d Kea images in compat.yml; this guard would be vacuous", len(badges), len(images))
	}
	for _, badge := range badges {
		if !readsIt(badge) {
			t.Errorf("README shows a Kea badge no Renovate pattern reads: %s", badge)
		}
	}
	for _, image := range images {
		if !readsIt(image) {
			t.Errorf("compat.yml runs a Kea image no Renovate pattern reads: %s", image)
		}
	}
}
