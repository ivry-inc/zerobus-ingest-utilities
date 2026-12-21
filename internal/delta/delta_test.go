package delta_test

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/bufbuild/protocompile"
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/ivry-inc/zerobus-ingest-utilities/internal/delta"
)

func compile(t *testing.T, syntax, body string) protoreflect.FileDescriptor {
	t.Helper()
	options, err := os.ReadFile("../../proto/zerobus/options.proto")
	if err != nil {
		t.Fatal(err)
	}
	src := syntax + "\npackage test;\nimport \"zerobus/options.proto\";\nimport \"google/protobuf/timestamp.proto\";\n" + body
	c := protocompile.Compiler{
		Resolver: protocompile.WithStandardImports(&protocompile.SourceResolver{
			Accessor: protocompile.SourceAccessorFromMap(map[string]string{
				"zerobus/options.proto": string(options),
				"test.proto":            src,
			}),
		}),
		SourceInfoMode: protocompile.SourceInfoStandard,
	}
	files, err := c.Compile(context.Background(), "test.proto")
	if err != nil {
		t.Fatalf("compile: %v\n%s", err, src)
	}
	return files[0]
}

func row(t *testing.T, syntax, body string) protoreflect.MessageDescriptor {
	t.Helper()
	md := compile(t, syntax, body).Messages().ByName("Row")
	if md == nil {
		t.Fatal("no message Row")
	}
	return md
}

func violationKeys(vs []delta.Violation) []string {
	keys := make([]string, 0, len(vs))
	for _, v := range vs {
		keys = append(keys, v.Rule+" "+string(v.Descriptor.FullName()))
	}
	slices.Sort(keys)
	return keys
}

func types(cols []delta.Column) map[string]string {
	m := map[string]string{}
	for _, c := range cols {
		m[c.Name] = c.Type
	}
	return m
}

const proto3 = `syntax = "proto3";`

func TestColumns(t *testing.T) {
	tests := []struct {
		name           string
		syntax         string
		body           string
		wantTypes      map[string]string
		wantViolations []string
	}{
		{
			name: "scalar defaults",
			body: `message Row {
				optional int32 i32 = 1;
				optional int64 i64 = 2;
				optional float f = 3;
				optional double d = 4;
				optional bool b = 5;
				optional string s = 6;
				optional bytes by = 7;
			}`,
			wantTypes: map[string]string{
				"i32": "INT", "i64": "BIGINT", "f": "FLOAT", "d": "DOUBLE",
				"b": "BOOLEAN", "s": "STRING", "by": "BINARY",
			},
		},
		{
			name: "allowed delta_type overrides",
			body: `message Row {
				optional int64 ts = 1 [(zerobus.delta_type) = "TIMESTAMP"];
				optional int64 ts_ntz = 2 [(zerobus.delta_type) = "TIMESTAMP_NTZ"];
				optional int32 day = 3 [(zerobus.delta_type) = "DATE"];
				optional int32 small = 4 [(zerobus.delta_type) = "SMALLINT"];
				optional int32 tiny = 5 [(zerobus.delta_type) = "TINYINT"];
				optional string json = 6 [(zerobus.delta_type) = "VARIANT"];
				optional string price = 7 [(zerobus.delta_type) = "DECIMAL(10,2)"];
				optional string widest = 8 [(zerobus.delta_type) = "DECIMAL(38,0)"];
				optional string all_scale = 9 [(zerobus.delta_type) = "DECIMAL(1,1)"];
				optional string spaced = 10 [(zerobus.delta_type) = "DECIMAL( 5 , 3 )"];
			}`,
			wantTypes: map[string]string{
				"ts": "TIMESTAMP", "ts_ntz": "TIMESTAMP_NTZ", "day": "DATE", "small": "SMALLINT",
				"tiny": "TINYINT", "json": "VARIANT", "price": "DECIMAL(10,2)", "widest": "DECIMAL(38,0)",
				"all_scale": "DECIMAL(1,1)", "spaced": "DECIMAL(5,3)",
			},
		},
		{
			name: "disallowed delta_type overrides",
			body: `message Inner { optional string v = 1; }
			message Row {
				optional int64 a = 1 [(zerobus.delta_type) = "DATE"];
				optional int32 b = 2 [(zerobus.delta_type) = "TIMESTAMP"];
				optional string c = 3 [(zerobus.delta_type) = "TIMESTAMP"];
				optional bool d = 4 [(zerobus.delta_type) = "BOOLEAN"];
				optional double e = 5 [(zerobus.delta_type) = "DECIMAL(10,2)"];
				optional float f = 6 [(zerobus.delta_type) = "DOUBLE"];
				optional bytes g = 7 [(zerobus.delta_type) = "STRING"];
				optional string h = 8 [(zerobus.delta_type) = "decimal(10,2)"];
				optional string i = 9 [(zerobus.delta_type) = "DECIMAL"];
				optional string j = 10 [(zerobus.delta_type) = "DECIMAL(0,0)"];
				optional string k = 11 [(zerobus.delta_type) = "DECIMAL(39,0)"];
				optional string l = 12 [(zerobus.delta_type) = "DECIMAL(5,6)"];
				optional int64 m = 13 [(zerobus.delta_type) = "BIGINT"];
				optional Inner n = 14 [(zerobus.delta_type) = "STRING"];
				map<string, int64> o = 15 [(zerobus.delta_type) = "TIMESTAMP"];
				optional string p = 16 [(zerobus.delta_type) = "DECIMAL(p,s)"];
			}`,
			wantViolations: []string{
				"ZEROBUS_DELTA_TYPE_VALID test.Row.a",
				"ZEROBUS_DELTA_TYPE_VALID test.Row.b",
				"ZEROBUS_DELTA_TYPE_VALID test.Row.c",
				"ZEROBUS_DELTA_TYPE_VALID test.Row.d",
				"ZEROBUS_DELTA_TYPE_VALID test.Row.e",
				"ZEROBUS_DELTA_TYPE_VALID test.Row.f",
				"ZEROBUS_DELTA_TYPE_VALID test.Row.g",
				"ZEROBUS_DELTA_TYPE_VALID test.Row.h",
				"ZEROBUS_DELTA_TYPE_VALID test.Row.i",
				"ZEROBUS_DELTA_TYPE_VALID test.Row.j",
				"ZEROBUS_DELTA_TYPE_VALID test.Row.k",
				"ZEROBUS_DELTA_TYPE_VALID test.Row.l",
				"ZEROBUS_DELTA_TYPE_VALID test.Row.m",
				"ZEROBUS_DELTA_TYPE_VALID test.Row.n",
				"ZEROBUS_DELTA_TYPE_VALID test.Row.o",
				"ZEROBUS_DELTA_TYPE_VALID test.Row.p",
			},
		},
		{
			name: "repeated",
			body: `message Item { optional string sku = 1; optional int32 qty = 2; }
			message Row {
				repeated string tags = 1;
				repeated int64 seen_at = 2 [(zerobus.delta_type) = "TIMESTAMP"];
				repeated Item items = 3;
				repeated int32 bad = 4 [(zerobus.delta_type) = "TIMESTAMP"];
			}`,
			wantTypes: map[string]string{
				"tags":    "ARRAY<STRING>",
				"seen_at": "ARRAY<TIMESTAMP>",
				"items":   "ARRAY<STRUCT<sku: STRING, qty: INT>>",
				"bad":     "ARRAY<INT>",
			},
			wantViolations: []string{"ZEROBUS_DELTA_TYPE_VALID test.Row.bad"},
		},
		{
			name: "maps with allowed keys",
			body: `message Item { optional string sku = 1; }
			message Row {
				map<string, int64> a = 1;
				map<int32, string> b = 2;
				map<int64, Item> c = 3;
				map<bool, bytes> d = 4;
			}`,
			wantTypes: map[string]string{
				"a": "MAP<STRING, BIGINT>",
				"b": "MAP<INT, STRING>",
				"c": "MAP<BIGINT, STRUCT<sku: STRING>>",
				"d": "MAP<BOOLEAN, BINARY>",
			},
		},
		{
			name: "maps with unsupported key or value types",
			body: `enum Color { COLOR_UNSPECIFIED = 0; }
			message Row {
				map<uint32, string> a = 1;
				map<sint64, string> b = 2;
				map<fixed32, string> c = 3;
				map<string, Color> d = 4;
				map<string, uint64> e = 5;
				map<string, google.protobuf.Timestamp> f = 6;
			}`,
			wantViolations: []string{
				"ZEROBUS_FIELD_TYPE_SUPPORTED test.Row.a",
				"ZEROBUS_FIELD_TYPE_SUPPORTED test.Row.b",
				"ZEROBUS_FIELD_TYPE_SUPPORTED test.Row.c",
				"ZEROBUS_FIELD_TYPE_SUPPORTED test.Row.e",
				"ZEROBUS_NO_ENUM test.Row.d",
				"ZEROBUS_NO_WELL_KNOWN_TYPE test.Row.f",
			},
		},
		{
			name: "nested structs",
			body: `message Attr { optional string type = 1; optional string value = 2; }
			message Device { optional string os = 1; repeated Attr attrs = 2; }
			message Row {
				optional Attr attr = 1;
				optional Device device = 2;
			}`,
			wantTypes: map[string]string{
				"attr":   "STRUCT<type: STRING, value: STRING>",
				"device": "STRUCT<os: STRING, attrs: ARRAY<STRUCT<type: STRING, value: STRING>>>",
			},
		},
		{
			name: "nested field without presence",
			body: `message Inner { string plain = 1; }
			message Row { optional Inner inner = 1; repeated Inner inners = 2; }`,
			wantViolations: []string{"ZEROBUS_FIELD_PRESENCE test.Inner.plain"},
		},
		{
			name: "recursive messages",
			body: `message Node { optional string v = 1; optional Node child = 2; }
			message A { optional B b = 1; }
			message B { repeated A a = 1; }
			message Row { optional Node node = 1; optional A a = 2; repeated Row rows = 3; }`,
			wantViolations: []string{
				"ZEROBUS_NO_RECURSION test.B.a",
				"ZEROBUS_NO_RECURSION test.Node.child",
				"ZEROBUS_NO_RECURSION test.Row.rows",
			},
		},
		{
			name: "enum",
			body: `enum Color { COLOR_UNSPECIFIED = 0; }
			message Row { optional Color color = 1; repeated Color colors = 2; }`,
			wantViolations: []string{"ZEROBUS_NO_ENUM test.Row.color", "ZEROBUS_NO_ENUM test.Row.colors"},
		},
		{
			name: "oneof",
			body: `message Row {
				oneof kind { string a = 1; int64 b = 2; }
				optional string c = 3;
			}`,
			wantViolations: []string{"ZEROBUS_NO_ONEOF test.Row.a", "ZEROBUS_NO_ONEOF test.Row.b"},
		},
		{
			name: "well-known type",
			body: `message Row { optional google.protobuf.Timestamp at = 1; repeated google.protobuf.Timestamp ats = 2; }`,
			wantViolations: []string{
				"ZEROBUS_NO_WELL_KNOWN_TYPE test.Row.at",
				"ZEROBUS_NO_WELL_KNOWN_TYPE test.Row.ats",
			},
		},
		{
			name: "unsigned, zigzag and fixed types",
			body: `message Row {
				optional uint32 a = 1;
				optional uint64 b = 2;
				optional sint32 c = 3;
				optional sint64 d = 4;
				optional fixed32 e = 5;
				optional fixed64 f = 6;
				optional sfixed32 g = 7;
				optional sfixed64 h = 8;
				repeated uint64 i = 9;
			}`,
			wantViolations: []string{
				"ZEROBUS_FIELD_TYPE_SUPPORTED test.Row.a",
				"ZEROBUS_FIELD_TYPE_SUPPORTED test.Row.b",
				"ZEROBUS_FIELD_TYPE_SUPPORTED test.Row.c",
				"ZEROBUS_FIELD_TYPE_SUPPORTED test.Row.d",
				"ZEROBUS_FIELD_TYPE_SUPPORTED test.Row.e",
				"ZEROBUS_FIELD_TYPE_SUPPORTED test.Row.f",
				"ZEROBUS_FIELD_TYPE_SUPPORTED test.Row.g",
				"ZEROBUS_FIELD_TYPE_SUPPORTED test.Row.h",
				"ZEROBUS_FIELD_TYPE_SUPPORTED test.Row.i",
			},
		},
		{
			name: "proto3 fields without explicit presence",
			body: `message Inner { optional string v = 1; }
			message Row {
				int32 a = 1;
				string b = 2;
				bool c = 3;
				repeated int32 d = 4;
				Inner e = 5;
				map<string, string> f = 6;
			}`,
			wantViolations: []string{
				"ZEROBUS_FIELD_PRESENCE test.Row.a",
				"ZEROBUS_FIELD_PRESENCE test.Row.b",
				"ZEROBUS_FIELD_PRESENCE test.Row.c",
			},
		},
		{
			name:      "proto2 optional and required",
			syntax:    `syntax = "proto2";`,
			body:      `message Row { optional int32 a = 1; required string b = 2; }`,
			wantTypes: map[string]string{"a": "INT", "b": "STRING"},
		},
		{
			name:           "proto2 group",
			syntax:         `syntax = "proto2";`,
			body:           `message Row { optional group G = 1 { optional int32 x = 2; } }`,
			wantViolations: []string{"ZEROBUS_FIELD_TYPE_SUPPORTED test.Row.g"},
		},
		{
			name:   "editions default presence",
			syntax: `edition = "2023";`,
			body: `message Row {
				int32 a = 1;
				string b = 2 [features.field_presence = IMPLICIT];
			}`,
			wantTypes:      map[string]string{"a": "INT", "b": "STRING"},
			wantViolations: []string{"ZEROBUS_FIELD_PRESENCE test.Row.b"},
		},
		{
			name:   "column names collide after normalization",
			syntax: `syntax = "proto2";`,
			body: `message Inner { optional string ab_c = 1; optional string abC = 2; }
			message Row {
				optional string user_id = 1;
				optional string userId = 2;
				optional string name = 3;
				optional string Name = 4;
				optional Inner inner = 5;
			}`,
			wantViolations: []string{
				"ZEROBUS_COLUMN_NAME_UNIQUE test.Inner.abC",
				"ZEROBUS_COLUMN_NAME_UNIQUE test.Row.Name",
				"ZEROBUS_COLUMN_NAME_UNIQUE test.Row.userId",
			},
		},
		{
			name:           "column limit counts top-level fields",
			body:           "message Row {\n" + scalarFields(delta.MaxColumns+1) + "}",
			wantViolations: []string{"ZEROBUS_COLUMN_LIMIT test.Row"},
		},
		{
			name: "column limit at the boundary",
			body: "message Row {\n" + scalarFields(delta.MaxColumns) + "}",
		},
		{
			name: "column limit counts nested fields",
			body: "message Inner {\n" + scalarFields(999) + "}\n" +
				"message Row { optional Inner a = 1; optional Inner b = 2; optional int32 c = 3; }",
			wantViolations: []string{"ZEROBUS_COLUMN_LIMIT test.Row"},
		},
		{
			name:           "column limit stops expanding shared messages",
			body:           diamondChain(40),
			wantViolations: []string{"ZEROBUS_COLUMN_LIMIT test.Row"},
		},
		{
			name:           "nesting deeper than the limit",
			body:           nestedChain(delta.MaxNestingDepth + 1),
			wantViolations: []string{fmt.Sprintf("ZEROBUS_NESTING_DEPTH test.M%d.next", delta.MaxNestingDepth)},
		},
		{
			name: "nesting at the limit",
			body: nestedChain(delta.MaxNestingDepth),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			syntax := tt.syntax
			if syntax == "" {
				syntax = proto3
			}
			cols, violations := delta.Columns(row(t, syntax, tt.body))
			if got := violationKeys(violations); !slices.Equal(got, tt.wantViolations) {
				t.Errorf("violations:\n got  %q\n want %q", got, tt.wantViolations)
			}
			got := types(cols)
			for name, want := range tt.wantTypes {
				if got[name] != want {
					t.Errorf("column %s: got type %q, want %q", name, got[name], want)
				}
			}
			for _, c := range cols {
				if !c.Nullable {
					t.Errorf("column %s is not nullable", c.Name)
				}
			}
		})
	}
}

func scalarFields(n int) string {
	var b strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&b, "optional int32 f%d = %d;\n", i, i)
	}
	return b.String()
}

// nestedChain returns Row -> M1 -> ... -> Mn, n levels of STRUCT nesting.
func nestedChain(n int) string {
	var b strings.Builder
	b.WriteString("message Row { optional M1 next = 1; }\n")
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, "message M%d { optional M%d next = 1; }\n", i, i+1)
	}
	fmt.Fprintf(&b, "message M%d { optional int32 leaf = 1; }\n", n)
	return b.String()
}

func TestColumnsComments(t *testing.T) {
	md := row(t, proto3, `message Row {
		// The page that was viewed,
		//   as an absolute path.
		optional string path = 1;
		optional int64 at = 2 [(zerobus.delta_type) = "TIMESTAMP"]; // trailing comments are ignored
	}`)
	cols, violations := delta.Columns(md)
	if len(violations) != 0 {
		t.Fatalf("unexpected violations: %v", violationKeys(violations))
	}
	want := []delta.Column{
		{Name: "path", Type: "STRING", Comment: "The page that was viewed, as an absolute path.", Nullable: true},
		{Name: "at", Type: "TIMESTAMP", Nullable: true},
	}
	if !reflect.DeepEqual(cols, want) {
		t.Errorf("got %+v, want %+v", cols, want)
	}
}

func TestIsTable(t *testing.T) {
	fd := compile(t, proto3, `message Row { option (zerobus.table) = true; }
	message Other {}`)
	if !delta.IsTable(fd.Messages().ByName("Row")) {
		t.Error("Row is not a table")
	}
	if delta.IsTable(fd.Messages().ByName("Other")) {
		t.Error("Other is a table")
	}
}

// diamondChain returns Row -> M1 -> ... -> Mn where each message holds two fields of the next one.
func diamondChain(n int) string {
	var b strings.Builder
	b.WriteString("message Row { optional M1 a = 1; optional M1 b = 2; }\n")
	for i := 1; i < n; i++ {
		fmt.Fprintf(&b, "message M%d { optional M%d a = 1; optional M%d b = 2; }\n", i, i+1, i+1)
	}
	fmt.Fprintf(&b, "message M%d { optional int32 leaf = 1; }\n", n)
	return b.String()
}
