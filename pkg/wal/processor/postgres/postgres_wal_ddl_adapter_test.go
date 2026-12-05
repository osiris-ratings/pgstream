// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"github.com/xataio/pgstream/pkg/wal"
)

func TestDDLAdapter_walDataToQueries(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		walData *wal.Data

		wantQueries []*query
		wantErr     error
	}{
		{
			name: "ok - CREATE TABLE with table object",
			walData: &wal.Data{
				Action: wal.LogicalMessageAction,
				Prefix: wal.DDLPrefix,
				Content: `{
					"ddl": "CREATE TABLE public.test_table (id integer PRIMARY KEY, name text);",
					"schema_name": "public",
					"command_tag": "CREATE TABLE",
					"objects": [
						{
							"type": "table",
							"identity": "public.test_table",
							"schema": "public"
						}
					]
				}`,
			},
			wantQueries: []*query{
				{
					schema: "public",
					table:  "test_table",
					sql:    "CREATE TABLE public.test_table (id integer PRIMARY KEY, name text);",
					isDDL:  true,
				},
			},
			wantErr: nil,
		},
		{
			name: "ok - ALTER TABLE with table object",
			walData: &wal.Data{
				Action: wal.LogicalMessageAction,
				Prefix: wal.DDLPrefix,
				Content: `{
					"ddl": "ALTER TABLE public.test_table ADD COLUMN email text;",
					"schema_name": "public",
					"command_tag": "ALTER TABLE",
					"objects": [
						{
							"type": "table",
							"identity": "public.test_table",
							"schema": "public"
						}
					]
				}`,
			},
			wantQueries: []*query{
				{
					schema: "public",
					table:  "test_table",
					sql:    "ALTER TABLE public.test_table ADD COLUMN email text;",
					isDDL:  true,
				},
			},
			wantErr: nil,
		},
		{
			name: "ok - DROP TABLE with table object",
			walData: &wal.Data{
				Action: wal.LogicalMessageAction,
				Prefix: wal.DDLPrefix,
				Content: `{
					"ddl": "DROP TABLE public.test_table;",
					"schema_name": "public",
					"command_tag": "DROP TABLE",
					"objects": [
						{
							"type": "table",
							"identity": "public.test_table",
							"schema": "public"
						}
					]
				}`,
			},
			wantQueries: []*query{
				{
					schema: "public",
					table:  "test_table",
					sql:    "DROP TABLE public.test_table;",
					isDDL:  true,
				},
			},
			wantErr: nil,
		},
		{
			name: "ok - CREATE INDEX without table object",
			walData: &wal.Data{
				Action: wal.LogicalMessageAction,
				Prefix: wal.DDLPrefix,
				Content: `{
					"ddl": "CREATE INDEX idx_test ON public.test_table(name);",
					"schema_name": "public",
					"command_tag": "CREATE INDEX",
					"objects": []
				}`,
			},
			wantQueries: []*query{
				{
					schema: "public",
					table:  "",
					sql:    "CREATE INDEX idx_test ON public.test_table(name);",
					isDDL:  true,
				},
			},
			wantErr: nil,
		},
		{
			name: "ok - CREATE SCHEMA without table object",
			walData: &wal.Data{
				Action: wal.LogicalMessageAction,
				Prefix: wal.DDLPrefix,
				Content: `{
					"ddl": "CREATE SCHEMA test_schema;",
					"schema_name": "test_schema",
					"command_tag": "CREATE SCHEMA",
					"objects": []
				}`,
			},
			wantQueries: []*query{
				{
					schema: "test_schema",
					table:  "",
					sql:    "CREATE SCHEMA test_schema;",
					isDDL:  true,
				},
			},
			wantErr: nil,
		},
		{
			name: "ok - GRANT statement",
			walData: &wal.Data{
				Action: wal.LogicalMessageAction,
				Prefix: wal.DDLPrefix,
				Content: `{
					"ddl": "GRANT SELECT ON public.test_table TO test_role;",
					"schema_name": "public",
					"command_tag": "GRANT",
					"objects": []
				}`,
			},
			wantQueries: []*query{
				{
					schema: "public",
					table:  "",
					sql:    "GRANT SELECT ON public.test_table TO test_role;",
					isDDL:  true,
				},
			},
			wantErr: nil,
		},
		{
			name: "error - not a DDL event (wrong action)",
			walData: &wal.Data{
				Action:  "I",
				Prefix:  wal.DDLPrefix,
				Content: `{"ddl": "CREATE TABLE test;"}`,
			},
			wantQueries: nil,
			wantErr:     wal.ErrNotDDLEvent,
		},
		{
			name: "error - not a DDL event (wrong prefix)",
			walData: &wal.Data{
				Action:  wal.LogicalMessageAction,
				Prefix:  "some.other.prefix",
				Content: `{"ddl": "CREATE TABLE test;"}`,
			},
			wantQueries: nil,
			wantErr:     wal.ErrNotDDLEvent,
		},
		{
			name: "error - invalid JSON content",
			walData: &wal.Data{
				Action:  wal.LogicalMessageAction,
				Prefix:  wal.DDLPrefix,
				Content: `{invalid json}`,
			},
			wantQueries: nil,
			wantErr:     wal.ErrInvalidDDLEventContent,
		},
		{
			name: "error - empty content",
			walData: &wal.Data{
				Action:  wal.LogicalMessageAction,
				Prefix:  wal.DDLPrefix,
				Content: ``,
			},
			wantQueries: nil,
			wantErr:     wal.ErrInvalidDDLEventContent,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			adapter := newDDLAdapter()
			queries, err := adapter.walDataToQueries(context.Background(), tc.walData)
			require.ErrorIs(t, err, tc.wantErr)
			require.ElementsMatch(t, queries, tc.wantQueries)
		})
	}
}

func TestTableDefinitionFallback(t *testing.T) {
	t.Parallel()

	columns := []wal.DDLColumn{
		{Attnum: 1, Name: "root_id", Type: "uuid", Nullable: true},
		{Attnum: 2, Name: "Total Count", Type: "numeric(10,2)", Nullable: false},
	}

	tests := []struct {
		name  string
		event *wal.DDLEvent

		want string
	}{
		{
			name: "create table as",
			event: &wal.DDLEvent{
				DDL:        "CREATE UNLOGGED TABLE private.candidates AS SELECT id AS root_id FROM t WHERE created_at >= $1",
				CommandTag: "CREATE TABLE AS",
				Objects:    []wal.DDLObject{{Type: "table", Identity: "private.candidates", Schema: "private", Columns: columns}},
			},
			want: `CREATE TABLE IF NOT EXISTS private.candidates ("root_id" uuid, "Total Count" numeric(10,2) NOT NULL)`,
		},
		{
			name: "an unlogged table stays unlogged",
			event: &wal.DDLEvent{
				DDL:        "CREATE UNLOGGED TABLE private.candidates AS SELECT id AS root_id FROM t WHERE created_at >= $1",
				CommandTag: "CREATE TABLE AS",
				Objects:    []wal.DDLObject{{Type: "table", Identity: "private.candidates", Schema: "private", Columns: columns[:1], Persistence: "unlogged"}},
			},
			want: `CREATE UNLOGGED TABLE IF NOT EXISTS private.candidates ("root_id" uuid)`,
		},
		{
			name: "a permanent table is created as one",
			event: &wal.DDLEvent{
				DDL:        "CREATE TABLE private.candidates AS SELECT id AS root_id FROM t WHERE created_at >= $1",
				CommandTag: "CREATE TABLE AS",
				Objects:    []wal.DDLObject{{Type: "table", Identity: "private.candidates", Schema: "private", Columns: columns[:1], Persistence: "permanent"}},
			},
			want: `CREATE TABLE IF NOT EXISTS private.candidates ("root_id" uuid)`,
		},
		{
			name: "select into, with an identity postgres quoted",
			event: &wal.DDLEvent{
				DDL:        `SELECT id AS root_id INTO "My Schema"."Candidates" FROM t`,
				CommandTag: "SELECT INTO",
				Objects:    []wal.DDLObject{{Type: "table", Identity: `"My Schema"."Candidates"`, Schema: "My Schema", Columns: columns[:1]}},
			},
			want: `CREATE TABLE IF NOT EXISTS "My Schema"."Candidates" ("root_id" uuid)`,
		},
		{
			name: "a plain create table has no fallback",
			event: &wal.DDLEvent{
				DDL:        "CREATE TABLE public.t (root_id uuid)",
				CommandTag: "CREATE TABLE",
				Objects:    []wal.DDLObject{{Type: "table", Identity: "public.t", Schema: "public", Columns: columns}},
			},
			want: "",
		},
		{
			name: "no fallback without the table's columns",
			event: &wal.DDLEvent{
				DDL:        "CREATE TABLE public.t AS SELECT 1",
				CommandTag: "CREATE TABLE AS",
				Objects:    []wal.DDLObject{{Type: "table", Identity: "public.t", Schema: "public"}},
			},
			want: "",
		},
		{
			name: "no fallback without a table object",
			event: &wal.DDLEvent{
				DDL:        "CREATE TABLE public.t AS SELECT 1",
				CommandTag: "CREATE TABLE AS",
			},
			want: "",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, tableDefinitionFallback(tc.event))
		})
	}
}
