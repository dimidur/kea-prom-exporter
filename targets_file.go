package main

// Reading a targets file: the YAML that lists several Keas by name, and where
// it is wrong when it cannot be used.
//
// One reason to change: the form of the targets file.

import (
	"errors"
	"fmt"

	"go.yaml.in/yaml/v4"
)

// Why a targets file cannot be used. None quotes the file, since a password
// may be pasted anywhere in it, and yaml's own errors quote what they refuse.
var (
	errTargetsNotYAML          = errors.New("not valid YAML")
	errTargetsShape            = errors.New("a key that is unknown or given twice, or a value of the wrong kind")
	errTargetsSeveralDocuments = errors.New("more than one YAML document")
	errNoTargets               = errors.New("no target is listed")
)

// targetsFile is the content of a targets file.
type targetsFile struct {
	Targets targetEntries `yaml:"targets"`
}

// targetEntries are the entries of a targets file by name.
type targetEntries map[targetName]targetEntry

// UnmarshalYAML reads the entries under node, refusing first a name that is
// not written out as text of a target's form. yaml on its own drops an entry
// whose name is null, and keeps only the last of two whose names are written
// differently but come to the same, as an alias or a tagged value may.
func (e *targetEntries) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.MappingNode {
		for i := 0; i < len(node.Content); i += 2 {
			name := node.Content[i]
			_, err := newTargetName(name.Value)
			if err != nil || name.Kind != yaml.ScalarNode || name.Style&yaml.TaggedStyle != 0 || name.ShortTag() == yamlNull {
				return lineProblem{line: name.Line, problem: errTargetName}
			}
		}
	}
	return node.Load((*map[targetName]targetEntry)(e), yaml.WithKnownFields())
}

// yamlNull is the tag of YAML's null, which is also what ~ and null mean.
const yamlNull = "!!null"

// lineProblem is a problem of a targets file on one line of it.
type lineProblem struct {
	line    int
	problem error
}

// Error gives the line and the problem.
func (p lineProblem) Error() string { return fmt.Sprintf("line %d: %v", p.line, p.problem) }

// Unwrap is the problem.
func (p lineProblem) Unwrap() error { return p.problem }

// parseTargets returns the targets that contents, a targets file, lists by
// name. It fails when contents is not one YAML document of the file's form
// with at least one target, or a name is not one a target may have.
func parseTargets(contents []byte) (targetEntries, error) {
	var documents []targetsFile
	if err := yaml.Load(contents, &documents, yaml.WithKnownFields(), yaml.WithAllDocuments()); err != nil {
		return nil, targetsProblem(err)
	}
	if len(documents) > 1 {
		return nil, errTargetsSeveralDocuments
	}
	if len(documents) == 0 || len(documents[0].Targets) == 0 {
		return nil, errNoTargets
	}
	return documents[0].Targets, nil
}

// targetsProblem says why yaml refused a targets file with err, and on which
// line when that is known, never in yaml's own words: of the first error yaml
// gives, the lineProblem it holds, or else what the stage it was found at
// says.
func targetsProblem(err error) error {
	located := &yaml.LoadError{}
	errors.As(err, &located)
	var known lineProblem
	if errors.As(located, &known) {
		return known
	}
	problem := errTargetsNotYAML
	if located.Stage == yaml.ConstructorStage {
		problem = errTargetsShape
	}
	if located.Mark.Line == 0 {
		return problem
	}
	return lineProblem{line: located.Mark.Line, problem: problem}
}
