// Command buf-plugin-zerobus is a buf check plugin that reports protobuf messages Zerobus Ingest cannot write.
package main

import (
	"context"
	"fmt"
	"strings"

	"buf.build/go/bufplugin/check"
	"buf.build/go/bufplugin/descriptor"
	"buf.build/go/bufplugin/info"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/ivry-inc/zerobus-ingest-utilities/internal/delta"
)

// RuleDeltaTypeUnchanged is the breaking rule that keeps each column's Delta type stable.
const RuleDeltaTypeUnchanged = "ZEROBUS_DELTA_TYPE_UNCHANGED"

var purposes = map[string]string{
	delta.RuleFieldTypeSupported: "Checks that table fields use int32, int64, float, double, bool, string, bytes or messages.",
	delta.RuleNoEnum:             "Checks that table fields are not enums.",
	delta.RuleNoOneof:            "Checks that table fields are not in a oneof.",
	delta.RuleNoWellKnownType:    "Checks that table fields do not use google.protobuf well-known types.",
	delta.RuleNoRecursion:        "Checks that table messages are not recursive.",
	delta.RuleFieldPresence:      "Checks that singular scalar table fields have explicit presence so zero values are not written as NULL.",
	delta.RuleDeltaTypeValid:     "Checks that (zerobus.delta_type) is a Delta type allowed for the field's protobuf type.",
	delta.RuleColumnNameUnique:   "Checks that field names stay unique once underscores are removed and case is ignored.",
	delta.RuleColumnLimit:        "Checks that a table message has at most 2000 fields including nested ones.",
	delta.RuleNestingDepth:       "Checks that STRUCT, ARRAY and MAP nesting in a table message is at most 100 levels.",
}

// Spec is the plugin's rule set.
var Spec = &check.Spec{
	Rules: append(lintRules(), &check.RuleSpec{
		ID:      RuleDeltaTypeUnchanged,
		Default: true,
		Purpose: "Checks that the Delta type of each column of a table message does not change.",
		Type:    check.RuleTypeBreaking,
		Handler: check.RuleHandlerFunc(checkDeltaTypeUnchanged),
	}),
	Info: &info.Spec{
		Documentation: "Checks that protobuf messages marked with (zerobus.table) can be ingested by Databricks Zerobus.",
		SPDXLicenseID: "Apache-2.0",
		LicenseURL:    "https://www.apache.org/licenses/LICENSE-2.0",
	},
}

func main() {
	check.Main(Spec)
}

func lintRules() []*check.RuleSpec {
	specs := make([]*check.RuleSpec, 0, len(delta.Rules))
	for _, rule := range delta.Rules {
		specs = append(specs, &check.RuleSpec{
			ID:      rule,
			Default: true,
			Purpose: purposes[rule],
			Type:    check.RuleTypeLint,
			Handler: lintHandler(rule),
		})
	}
	return specs
}

func lintHandler(rule string) check.RuleHandler {
	return check.RuleHandlerFunc(func(_ context.Context, w check.ResponseWriter, req check.Request) error {
		imports := map[string]bool{}
		for _, f := range req.FileDescriptors() {
			if f.IsImport() {
				imports[f.ProtoreflectFileDescriptor().Path()] = true
			}
		}
		seen := map[string]bool{}
		for _, md := range tables(req.FileDescriptors()) {
			_, violations := delta.Columns(md)
			for _, v := range violations {
				if v.Rule != rule {
					continue
				}
				d, msg := v.Descriptor, v.Message
				if imports[d.ParentFile().Path()] && v.Root != nil {
					d, msg = v.Root, fmt.Sprintf("%s (in imported %s)", msg, v.Descriptor.FullName())
				}
				key := string(d.FullName()) + "\x00" + msg
				if seen[key] {
					continue
				}
				seen[key] = true
				w.AddAnnotation(check.WithDescriptor(d), check.WithMessage(msg))
			}
		}
		return nil
	})
}

func checkDeltaTypeUnchanged(_ context.Context, w check.ResponseWriter, req check.Request) error {
	current := map[protoreflect.FullName]protoreflect.MessageDescriptor{}
	for _, f := range req.FileDescriptors() {
		forEachMessage(f.ProtoreflectFileDescriptor().Messages(), func(md protoreflect.MessageDescriptor) {
			current[md.FullName()] = md
		})
	}
	for _, prev := range tables(req.AgainstFileDescriptors()) {
		md, ok := current[prev.FullName()]
		if !ok {
			continue
		}
		prevCols, _ := delta.Columns(prev)
		cols, _ := delta.Columns(md)
		prevTypes := map[string]string{}
		for _, c := range prevCols {
			prevTypes[c.Name] = c.Type
		}
		for _, c := range cols {
			old, ok := prevTypes[c.Name]
			if !ok || old == c.Type || strings.Contains(old, "?") || strings.Contains(c.Type, "?") {
				continue
			}
			field := protoreflect.Name(c.Name)
			w.AddAnnotation(
				check.WithDescriptor(md.Fields().ByName(field)),
				check.WithAgainstDescriptor(prev.Fields().ByName(field)),
				check.WithMessagef("column %s of %s changed Delta type from %s to %s", c.Name, md.FullName(), old, c.Type),
			)
		}
	}
	return nil
}

func tables(files []descriptor.FileDescriptor) []protoreflect.MessageDescriptor {
	var out []protoreflect.MessageDescriptor
	for _, f := range files {
		if f.IsImport() {
			continue
		}
		forEachMessage(f.ProtoreflectFileDescriptor().Messages(), func(md protoreflect.MessageDescriptor) {
			if delta.IsTable(md) {
				out = append(out, md)
			}
		})
	}
	return out
}

func forEachMessage(mds protoreflect.MessageDescriptors, f func(protoreflect.MessageDescriptor)) {
	for i := range mds.Len() {
		md := mds.Get(i)
		f(md)
		forEachMessage(md.Messages(), f)
	}
}
