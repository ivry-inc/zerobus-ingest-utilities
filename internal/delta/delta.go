// Package delta maps protobuf messages to the Delta table columns Zerobus Ingest writes into.
package delta

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/reflect/protoregistry"
	"google.golang.org/protobuf/types/descriptorpb"

	zerobuspb "github.com/ivry-inc/zerobus-ingest-utilities/gen/go/zerobus"
)

// Rule IDs identify each kind of Violation.
const (
	RuleFieldTypeSupported = "ZEROBUS_FIELD_TYPE_SUPPORTED"
	RuleNoEnum             = "ZEROBUS_NO_ENUM"
	RuleNoOneof            = "ZEROBUS_NO_ONEOF"
	RuleNoWellKnownType    = "ZEROBUS_NO_WELL_KNOWN_TYPE"
	RuleNoRecursion        = "ZEROBUS_NO_RECURSION"
	RuleFieldPresence      = "ZEROBUS_FIELD_PRESENCE"
	RuleDeltaTypeValid     = "ZEROBUS_DELTA_TYPE_VALID"
	RuleColumnNameUnique   = "ZEROBUS_COLUMN_NAME_UNIQUE"
	RuleColumnLimit        = "ZEROBUS_COLUMN_LIMIT"
	RuleNestingDepth       = "ZEROBUS_NESTING_DEPTH"
)

// Rules lists every rule ID.
var Rules = []string{
	RuleFieldTypeSupported,
	RuleNoEnum,
	RuleNoOneof,
	RuleNoWellKnownType,
	RuleNoRecursion,
	RuleFieldPresence,
	RuleDeltaTypeValid,
	RuleColumnNameUnique,
	RuleColumnLimit,
	RuleNestingDepth,
}

// MaxColumns is the largest number of fields, nested ones included, Zerobus accepts.
const MaxColumns = 2000

// MaxNestingDepth is the deepest STRUCT/ARRAY/MAP nesting Zerobus accepts.
const MaxNestingDepth = 100

// Column is one column of a Delta table.
type Column struct {
	Name     string
	Type     string
	Comment  string
	Nullable bool
}

// Violation is a reason a message cannot be ingested by Zerobus.
type Violation struct {
	// Descriptor is the field or message the violation is reported on.
	Descriptor protoreflect.Descriptor
	// Root is the top-level field of the table the violation was reached through, or nil for the table itself.
	Root    protoreflect.FieldDescriptor
	Rule    string
	Message string
}

// IsTable reports whether the message is marked with (zerobus.table) = true.
func IsTable(md protoreflect.MessageDescriptor) bool {
	opts := &descriptorpb.MessageOptions{}
	resolveOptions(md.Options(), opts)
	return proto.GetExtension(opts, zerobuspb.E_Table).(bool)
}

// DeltaTypeOption returns the field's (zerobus.delta_type) option, or "" when unset.
func DeltaTypeOption(fd protoreflect.FieldDescriptor) string {
	opts := &descriptorpb.FieldOptions{}
	resolveOptions(fd.Options(), opts)
	return proto.GetExtension(opts, zerobuspb.E_DeltaType).(string)
}

func resolveOptions(src proto.Message, dst proto.Message) {
	if src == nil || !src.ProtoReflect().IsValid() {
		return
	}
	b, err := proto.Marshal(src)
	if err != nil {
		panic(fmt.Sprintf("marshal options: %v", err))
	}
	if err := (proto.UnmarshalOptions{Resolver: protoregistry.GlobalTypes}).Unmarshal(b, dst); err != nil {
		panic(fmt.Sprintf("unmarshal options: %v", err))
	}
}

// Columns returns the Delta columns for md and every reason Zerobus would reject it.
func Columns(md protoreflect.MessageDescriptor) ([]Column, []Violation) {
	w := &walker{seen: map[string]bool{}}
	fields := md.Fields()
	cols := make([]Column, 0, fields.Len())
	w.checkNames(md)
	for i := range fields.Len() {
		fd := fields.Get(i)
		w.root = fd
		cols = append(cols, Column{
			Name:     string(fd.Name()),
			Type:     w.fieldType(fd, []protoreflect.MessageDescriptor{md}, 0),
			Comment:  leadingComment(fd),
			Nullable: true,
		})
	}
	w.root = nil
	if w.count > MaxColumns {
		w.add(md, RuleColumnLimit, fmt.Sprintf("%s has %d fields including nested ones; Zerobus accepts at most %d", md.FullName(), w.count, MaxColumns))
	}
	return cols, w.violations
}

type walker struct {
	violations []Violation
	seen       map[string]bool
	count      int
	root       protoreflect.FieldDescriptor
}

func (w *walker) add(d protoreflect.Descriptor, rule, msg string) {
	key := string(d.FullName()) + "\x00" + rule + "\x00" + msg
	if w.seen[key] {
		return
	}
	w.seen[key] = true
	w.violations = append(w.violations, Violation{Descriptor: d, Root: w.root, Rule: rule, Message: msg})
}

func (w *walker) checkNames(md protoreflect.MessageDescriptor) {
	byKey := map[string]protoreflect.FieldDescriptor{}
	fields := md.Fields()
	for i := range fields.Len() {
		fd := fields.Get(i)
		key := strings.ToLower(normalizeName(string(fd.Name())))
		if prev, ok := byKey[key]; ok {
			w.add(fd, RuleColumnNameUnique, fmt.Sprintf("%s collides with %s once underscores are removed", fd.Name(), prev.Name()))
			continue
		}
		byKey[key] = fd
	}
}

func normalizeName(name string) string {
	var b strings.Builder
	upper := false
	for _, r := range name {
		if r == '_' {
			upper = true
			continue
		}
		if upper {
			b.WriteString(strings.ToUpper(string(r)))
			upper = false
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

func (w *walker) fieldType(fd protoreflect.FieldDescriptor, stack []protoreflect.MessageDescriptor, depth int) string {
	w.count++
	if od := fd.ContainingOneof(); od != nil && !od.IsSynthetic() {
		w.add(fd, RuleNoOneof, fmt.Sprintf("%s is in oneof %s; Zerobus does not support oneofs", fd.Name(), od.Name()))
	}
	override := DeltaTypeOption(fd)
	if fd.IsMap() {
		if override != "" {
			w.add(fd, RuleDeltaTypeValid, fmt.Sprintf("%s: delta_type is not allowed on map fields", fd.Name()))
		}
		if depth+1 > MaxNestingDepth {
			w.add(fd, RuleNestingDepth, fmt.Sprintf("%s nests deeper than %d levels", fd.Name(), MaxNestingDepth))
			return "MAP<?>"
		}
		w.count += 2
		k := w.elemType(fd, fd.MapKey(), "", stack, depth+1)
		v := w.elemType(fd, fd.MapValue(), "", stack, depth+1)
		return "MAP<" + k + ", " + v + ">"
	}
	if fd.IsList() {
		if depth+1 > MaxNestingDepth {
			w.add(fd, RuleNestingDepth, fmt.Sprintf("%s nests deeper than %d levels", fd.Name(), MaxNestingDepth))
			return "ARRAY<?>"
		}
		return "ARRAY<" + w.elemType(fd, fd, override, stack, depth+1) + ">"
	}
	if fd.Kind() != protoreflect.MessageKind && fd.Kind() != protoreflect.GroupKind && !fd.HasPresence() {
		w.add(fd, RuleFieldPresence, fmt.Sprintf("%s needs explicit presence (proto3 optional); otherwise zero values arrive as NULL", fd.Name()))
	}
	return w.elemType(fd, fd, override, stack, depth)
}

// elemType renders the type of value, the field itself or a map key/value, reporting on field.
func (w *walker) elemType(field, value protoreflect.FieldDescriptor, override string, stack []protoreflect.MessageDescriptor, depth int) string {
	switch value.Kind() {
	case protoreflect.EnumKind:
		w.add(field, RuleNoEnum, fmt.Sprintf("%s is an enum; Zerobus does not support enums, use string or int32", field.Name()))
		return "?"
	case protoreflect.GroupKind:
		w.add(field, RuleFieldTypeSupported, fmt.Sprintf("%s is a group; Zerobus does not support groups", field.Name()))
		return "?"
	case protoreflect.MessageKind:
		if override != "" {
			w.add(field, RuleDeltaTypeValid, fmt.Sprintf("%s: delta_type is not allowed on message fields", field.Name()))
		}
		return w.structType(field, value.Message(), stack, depth)
	}
	base, ok := defaultTypes[value.Kind()]
	if !ok {
		w.add(field, RuleFieldTypeSupported, fmt.Sprintf("%s has type %s; Zerobus supports int32, int64, float, double, bool, string and bytes", field.Name(), value.Kind()))
		return "?"
	}
	if override == "" {
		return base
	}
	t, err := overrideType(value.Kind(), override)
	if err != nil {
		w.add(field, RuleDeltaTypeValid, fmt.Sprintf("%s: %v", field.Name(), err))
		return base
	}
	return t
}

func (w *walker) structType(field protoreflect.FieldDescriptor, md protoreflect.MessageDescriptor, stack []protoreflect.MessageDescriptor, depth int) string {
	if strings.HasPrefix(string(md.FullName()), "google.protobuf.") {
		w.add(field, RuleNoWellKnownType, fmt.Sprintf("%s has type %s; Zerobus does not support well-known types", field.Name(), md.FullName()))
		return "?"
	}
	for _, s := range stack {
		if s.FullName() == md.FullName() {
			w.add(field, RuleNoRecursion, fmt.Sprintf("%s makes %s recursive; Zerobus does not support recursive messages", field.Name(), md.FullName()))
			return "?"
		}
	}
	if depth+1 > MaxNestingDepth {
		w.add(field, RuleNestingDepth, fmt.Sprintf("%s nests deeper than %d levels", field.Name(), MaxNestingDepth))
		return "STRUCT<?>"
	}
	if w.count > MaxColumns {
		return "STRUCT<?>"
	}
	w.checkNames(md)
	stack = append(stack[:len(stack):len(stack)], md)
	fields := md.Fields()
	parts := make([]string, 0, fields.Len())
	for i := range fields.Len() {
		fd := fields.Get(i)
		parts = append(parts, string(fd.Name())+": "+w.fieldType(fd, stack, depth+1))
	}
	return "STRUCT<" + strings.Join(parts, ", ") + ">"
}

var defaultTypes = map[protoreflect.Kind]string{
	protoreflect.Int32Kind:  "INT",
	protoreflect.Int64Kind:  "BIGINT",
	protoreflect.FloatKind:  "FLOAT",
	protoreflect.DoubleKind: "DOUBLE",
	protoreflect.BoolKind:   "BOOLEAN",
	protoreflect.StringKind: "STRING",
	protoreflect.BytesKind:  "BINARY",
}

var overrides = map[protoreflect.Kind][]string{
	protoreflect.Int64Kind:  {"TIMESTAMP", "TIMESTAMP_NTZ"},
	protoreflect.Int32Kind:  {"DATE", "SMALLINT", "TINYINT"},
	protoreflect.StringKind: {"VARIANT"},
}

var decimalRe = regexp.MustCompile(`^DECIMAL\(\s*(\d+)\s*,\s*(\d+)\s*\)$`)

func overrideType(kind protoreflect.Kind, override string) (string, error) {
	allowed := overrides[kind]
	if kind == protoreflect.StringKind {
		if m := decimalRe.FindStringSubmatch(override); m != nil {
			p, _ := strconv.Atoi(m[1])
			s, _ := strconv.Atoi(m[2])
			if p < 1 || p > 38 || s > p {
				return "", fmt.Errorf("delta_type %q needs 1 <= precision <= 38 and 0 <= scale <= precision", override)
			}
			return fmt.Sprintf("DECIMAL(%d,%d)", p, s), nil
		}
	}
	for _, a := range allowed {
		if a == override {
			return a, nil
		}
	}
	if len(allowed) == 0 {
		return "", fmt.Errorf("delta_type is not allowed on %s fields", kind)
	}
	if kind == protoreflect.StringKind {
		allowed = append(allowed, "DECIMAL(p,s)")
	}
	return "", fmt.Errorf("delta_type %q is not allowed on %s fields; use one of %s", override, kind, strings.Join(allowed, ", "))
}

func leadingComment(d protoreflect.Descriptor) string {
	loc := d.ParentFile().SourceLocations().ByDescriptor(d)
	return strings.Join(strings.Fields(loc.LeadingComments), " ")
}
