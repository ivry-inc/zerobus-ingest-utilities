package main

import (
	"testing"

	"buf.build/go/bufplugin/check/checktest"

	"github.com/ivry-inc/zerobus-ingest-utilities/internal/delta"
)

func TestSpec(t *testing.T) {
	checktest.SpecTest(t, Spec)
}

func lintFiles(file string) *checktest.ProtoFileSpec {
	return &checktest.ProtoFileSpec{
		DirPaths:  []string{"testdata/lint", "../../proto"},
		FilePaths: []string{file},
	}
}

func at(file string, startLine, startColumn, endLine, endColumn int) *checktest.ExpectedFileLocation {
	return &checktest.ExpectedFileLocation{
		FileName:    file,
		StartLine:   startLine,
		StartColumn: startColumn,
		EndLine:     endLine,
		EndColumn:   endColumn,
	}
}

func TestLint(t *testing.T) {
	tests := []struct {
		rule string
		file string
		want []checktest.ExpectedAnnotation
	}{
		{delta.RuleFieldTypeSupported, "field_type_supported.proto", []checktest.ExpectedAnnotation{{
			FileLocation: at("field_type_supported.proto", 9, 2, 9, 31),
		}}},
		{delta.RuleNoEnum, "no_enum.proto", []checktest.ExpectedAnnotation{{
			FileLocation: at("no_enum.proto", 13, 2, 13, 20),
		}}},
		{delta.RuleNoOneof, "no_oneof.proto", []checktest.ExpectedAnnotation{{
			FileLocation: at("no_oneof.proto", 10, 4, 10, 20),
		}}},
		{delta.RuleNoWellKnownType, "no_well_known_type.proto", []checktest.ExpectedAnnotation{{
			FileLocation: at("no_well_known_type.proto", 10, 2, 10, 43),
		}}},
		{delta.RuleNoRecursion, "no_recursion.proto", []checktest.ExpectedAnnotation{{
			FileLocation: at("no_recursion.proto", 9, 2, 9, 19),
		}}},
		{delta.RuleFieldPresence, "field_presence.proto", []checktest.ExpectedAnnotation{{
			FileLocation: at("field_presence.proto", 9, 2, 9, 16),
		}}},
		{delta.RuleFieldPresence, "imported_message.proto", []checktest.ExpectedAnnotation{{
			Message:      "city needs explicit presence (proto3 optional); otherwise zero values arrive as NULL (in imported example.imported.Address.city)",
			FileLocation: at("imported_message.proto", 9, 2, 9, 48),
		}}},
		{delta.RuleDeltaTypeValid, "delta_type_valid.proto", []checktest.ExpectedAnnotation{{
			FileLocation: at("delta_type_valid.proto", 9, 2, 9, 69),
		}}},
		{delta.RuleColumnNameUnique, "column_name_unique.proto", []checktest.ExpectedAnnotation{{
			FileLocation: at("column_name_unique.proto", 10, 2, 10, 30),
		}}},
		{delta.RuleColumnLimit, "column_limit.proto", []checktest.ExpectedAnnotation{{
			FileLocation: at("column_limit.proto", 32, 0, 54, 1),
		}}},
		{delta.RuleNestingDepth, "nesting_depth.proto", []checktest.ExpectedAnnotation{{
			FileLocation: at("nesting_depth.proto", 409, 2, 409, 16),
		}}},
	}
	for _, tt := range tests {
		t.Run(tt.rule, func(t *testing.T) {
			for i := range tt.want {
				tt.want[i].RuleID = tt.rule
			}
			checktest.CheckTest{
				Request:             &checktest.RequestSpec{Files: lintFiles(tt.file), RuleIDs: []string{tt.rule}},
				Spec:                Spec,
				ExpectedAnnotations: tt.want,
			}.Run(t)
		})
		t.Run(tt.rule+"/valid", func(t *testing.T) {
			checktest.CheckTest{
				Request: &checktest.RequestSpec{Files: lintFiles("valid.proto"), RuleIDs: []string{tt.rule}},
				Spec:    Spec,
			}.Run(t)
		})
	}
}

func TestDeltaTypeUnchanged(t *testing.T) {
	files := func(dir string) *checktest.ProtoFileSpec {
		return &checktest.ProtoFileSpec{
			DirPaths:  []string{"testdata/breaking/" + dir, "../../proto"},
			FilePaths: []string{"page_view.proto"},
		}
	}
	change := func(message string, line, endColumn, againstLine, againstEndColumn int) checktest.ExpectedAnnotation {
		return checktest.ExpectedAnnotation{
			RuleID:              RuleDeltaTypeUnchanged,
			Message:             message,
			FileLocation:        at("page_view.proto", line, 2, line, endColumn),
			AgainstFileLocation: at("page_view.proto", againstLine, 2, againstLine, againstEndColumn),
		}
	}
	t.Run("changed", func(t *testing.T) {
		checktest.CheckTest{
			Request: &checktest.RequestSpec{
				Files:        files("current"),
				AgainstFiles: files("previous"),
				RuleIDs:      []string{RuleDeltaTypeUnchanged},
			},
			Spec: Spec,
			ExpectedAnnotations: []checktest.ExpectedAnnotation{
				change("column viewed_at of example.PageView changed Delta type from TIMESTAMP to TIMESTAMP_NTZ", 14, 72, 14, 68),
				change("column address of example.PageView changed Delta type from STRUCT<postal_code: STRING> to STRUCT<postal_code: INT>", 15, 22, 15, 22),
				change("column amount of example.Order changed Delta type from DECIMAL(10,2) to DECIMAL(12,2)", 19, 70, 21, 70),
			},
		}.Run(t)
	})
	t.Run("unchanged", func(t *testing.T) {
		checktest.CheckTest{
			Request: &checktest.RequestSpec{
				Files:        files("previous"),
				AgainstFiles: files("previous"),
				RuleIDs:      []string{RuleDeltaTypeUnchanged},
			},
			Spec: Spec,
		}.Run(t)
	})
}
