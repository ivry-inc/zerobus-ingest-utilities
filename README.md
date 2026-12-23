# zerobus-ingest-utilities

Tools for services that write protobuf messages to a Delta table through
[Databricks Zerobus Ingest](https://docs.databricks.com/aws/en/ingestion/zerobus-overview).

Zerobus writes into a table that already exists and rejects a protobuf schema
that does not fit it. These tools treat the `.proto` file as the source of truth:

- `buf-plugin-zerobus` is a [buf check plugin](https://buf.build/docs/cli/buf-plugins/overview/)
  that lints a proto for things Zerobus cannot ingest, and flags Delta column
  type changes as breaking.
- `protoc-gen-delta-table` is a protoc plugin that generates the table's column
  list from the proto, as JSON shaped like the `column` blocks of Terraform's
  `databricks_sql_table`.

Both plugins share one mapping, so a proto that passes the lint always generates.

## Options

Import `zerobus/options.proto` (copy [`proto/zerobus/options.proto`](proto/zerobus/options.proto)
into your module) and mark each message that is a table row
(from [`examples/`](examples)):

```proto
syntax = "proto3";

package shop.v1;

import "zerobus/options.proto";

// Order is one placed order.
message Order {
  option (zerobus.table) = true;

  // Unique ID of the order.
  optional string order_id = 1;
  // When the order was placed.
  optional int64 placed_at = 2 [(zerobus.delta_type) = "TIMESTAMP"];
  // Order total in the order's currency.
  optional string total = 3 [(zerobus.delta_type) = "DECIMAL(12,2)"];
  repeated LineItem line_items = 4;
  map<string, string> labels = 5;
}

// LineItem is one product in an order.
message LineItem {
  optional string sku = 1;
  optional int32 quantity = 2;
}
```

- `(zerobus.table)` (message option): marks the message as a Delta table row.
  Only marked messages, and the messages they reach, are checked and generated.
- `(zerobus.delta_type)` (field option): overrides the field's default Delta
  type. On a repeated field it applies to the element type. Allowed values:

  | Proto type | `delta_type`                                          |
  | ---------- | ----------------------------------------------------- |
  | `int64`    | `TIMESTAMP`, `TIMESTAMP_NTZ` (epoch microseconds)     |
  | `int32`    | `DATE` (days since epoch), `SMALLINT`, `TINYINT`      |
  | `string`   | `VARIANT` (JSON text), `DECIMAL(p,s)` (1 ≤ p ≤ 38, 0 ≤ s ≤ p) |

## Type mapping

| Proto            | Delta                    |
| ---------------- | ------------------------ |
| `int32`          | `INT`                    |
| `int64`          | `BIGINT`                 |
| `float`          | `FLOAT`                  |
| `double`         | `DOUBLE`                 |
| `bool`           | `BOOLEAN`                |
| `string`         | `STRING`                 |
| `bytes`          | `BINARY`                 |
| `repeated T`     | `ARRAY<T>`               |
| `map<K, V>`      | `MAP<K, V>`              |
| message          | `STRUCT<name: TYPE, ...>` |

Every column is nullable. Unsigned, zigzag and fixed-width integers, enums,
groups, oneofs, `google.protobuf.*` well-known types and recursive messages are
not supported by Zerobus.

Singular scalar fields need explicit presence (`optional` in proto3). Without
it, proto3 does not serialize a zero value, so `0`, `false` and `""` arrive in
the table as `NULL`.

## Rules

Lint rules (all on by default):

| Rule ID                         | Checks                                                              |
| ------------------------------- | ------------------------------------------------------------------- |
| `ZEROBUS_FIELD_TYPE_SUPPORTED`  | No `uint*`, `sint*`, `fixed*`, `sfixed*` or group fields            |
| `ZEROBUS_NO_ENUM`               | No enum fields                                                      |
| `ZEROBUS_NO_ONEOF`              | No oneofs (proto3 `optional` is fine)                               |
| `ZEROBUS_NO_WELL_KNOWN_TYPE`    | No `google.protobuf.*` message fields                               |
| `ZEROBUS_NO_RECURSION`          | No message that contains itself, directly or indirectly             |
| `ZEROBUS_FIELD_PRESENCE`        | Singular scalar fields have explicit presence                       |
| `ZEROBUS_DELTA_TYPE_VALID`      | `delta_type` is one of the allowed values for the field's type      |
| `ZEROBUS_COLUMN_NAME_UNIQUE`    | Field names stay unique after camel-case and case-insensitive normalization |
| `ZEROBUS_COLUMN_LIMIT`          | A table has at most 2000 columns, nested fields included            |
| `ZEROBUS_NESTING_DEPTH`         | `STRUCT`/`ARRAY`/`MAP` nesting is at most 100 levels                |

Breaking rule:

| Rule ID                         | Checks                                                              |
| ------------------------------- | ------------------------------------------------------------------- |
| `ZEROBUS_DELTA_TYPE_UNCHANGED`  | A column's Delta type does not change from the previous version     |

## Usage

`buf.yaml`:

```yaml
version: v2
modules:
  - path: proto
lint:
  use:
    - STANDARD
    - ZEROBUS_FIELD_TYPE_SUPPORTED
    - ZEROBUS_NO_ENUM
    - ZEROBUS_NO_ONEOF
    - ZEROBUS_NO_WELL_KNOWN_TYPE
    - ZEROBUS_NO_RECURSION
    - ZEROBUS_FIELD_PRESENCE
    - ZEROBUS_DELTA_TYPE_VALID
    - ZEROBUS_COLUMN_NAME_UNIQUE
    - ZEROBUS_COLUMN_LIMIT
    - ZEROBUS_NESTING_DEPTH
  ignore_only:
    PACKAGE_VERSION_SUFFIX:
      - proto/zerobus/options.proto
breaking:
  use:
    - FILE
    - ZEROBUS_DELTA_TYPE_UNCHANGED
plugins:
  - plugin: buf-plugin-zerobus
```

Then `buf lint` and `buf breaking --against '.git#branch=main'`. Plugin rules
run only when listed in `lint.use`, and the copied `options.proto` is excluded
from `PACKAGE_VERSION_SUFFIX` because its package has no version.

`buf.gen.yaml`:

```yaml
version: v2
plugins:
  - local: protoc-gen-delta-table
    out: gen/delta
```

`buf generate` writes one file per table message, at
`<package path>/<Message>.columns.json`, e.g. `gen/delta/shop/v1/Order.columns.json`:

```json
[
  {
    "name": "order_id",
    "type": "STRING",
    "comment": "Unique ID of the order.",
    "nullable": true
  },
  {
    "name": "placed_at",
    "type": "TIMESTAMP",
    "comment": "When the order was placed.",
    "nullable": true
  },
  {
    "name": "total",
    "type": "DECIMAL(12,2)",
    "comment": "Order total in the order's currency.",
    "nullable": true
  },
  {
    "name": "line_items",
    "type": "ARRAY<STRUCT<sku: STRING, quantity: INT>>",
    "comment": "",
    "nullable": true
  },
  {
    "name": "labels",
    "type": "MAP<STRING, STRING>",
    "comment": "",
    "nullable": true
  }
]
```

The comment is the field's leading proto comment. Generation fails on any lint
violation.

In Terraform:

```hcl
resource "databricks_sql_table" "order" {
  # ...
  dynamic "column" {
    for_each = jsondecode(file("gen/delta/shop/v1/Order.columns.json"))
    content {
      name     = column.value.name
      type     = column.value.type
      nullable = column.value.nullable
      comment  = column.value.comment
    }
  }
}
```

## Installation

With [mise](https://mise.jdx.dev/):

```toml
[tools]
"github:ivry-inc/zerobus-ingest-utilities" = "latest"
```

Each release archive has a build provenance attestation; check one with
`gh attestation verify <archive> -R ivry-inc/zerobus-ingest-utilities`.

With Go:

```sh
go install github.com/ivry-inc/zerobus-ingest-utilities/cmd/protoc-gen-delta-table@latest
go install github.com/ivry-inc/zerobus-ingest-utilities/cmd/buf-plugin-zerobus@latest
```

## License

Apache License 2.0. See [LICENSE](LICENSE).
