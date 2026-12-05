// SPDX-License-Identifier: Apache-2.0

package postgres

import (
	"context"
	"strings"

	pglib "github.com/xataio/pgstream/internal/postgres"
	"github.com/xataio/pgstream/pkg/wal"
)

// Command tags of the statements that create a table from a query.
const (
	tagCreateTableAs = "CREATE TABLE AS"
	tagSelectInto    = "SELECT INTO"
)

type ddlAdapter struct{}

func newDDLAdapter() *ddlAdapter {
	return &ddlAdapter{}
}

func (a *ddlAdapter) walDataToQueries(ctx context.Context, d *wal.Data) ([]*query, error) {
	ddlEvent, err := wal.WalDataToDDLEvent(d)
	if err != nil {
		return nil, err
	}

	tableName := ""
	tableObjects := ddlEvent.GetTableObjects()
	if len(tableObjects) > 0 {
		tableName = tableObjects[0].GetTable()
	}

	q := a.newDDLQuery(ddlEvent.SchemaName, tableName, ddlEvent.DDL)
	q.fallbackSQL = tableDefinitionFallback(ddlEvent)
	return []*query{q}, nil
}

// tableDefinitionFallback returns a statement that creates the table of a
// CREATE TABLE AS or SELECT INTO from the columns the event carries, or an
// empty string for any other event.
//
// Such a statement is a query as well as a definition, and its text is not
// always enough to run it again: sent with bind parameters, it holds $1 where
// the source had a value, and its query may read tables the target does not
// have. When it cannot be replayed the definition still can, so the table
// exists for the statements that follow it and for the rows replicated into
// it. The columns of such a table have no defaults or constraints to carry.
// The table is unlogged when the event says the source's is; an event from a
// source that does not report persistence gives a permanent table.
func tableDefinitionFallback(e *wal.DDLEvent) string {
	if e.CommandTag != tagCreateTableAs && e.CommandTag != tagSelectInto {
		return ""
	}
	tables := e.GetTableObjects()
	if len(tables) != 1 || len(tables[0].Columns) == 0 {
		return ""
	}

	table := tables[0]
	cols := make([]string, 0, len(table.Columns))
	for _, c := range table.Columns {
		// The type is format_type() output, already valid SQL.
		col := pglib.QuoteRawIdentifier(c.Name) + " " + c.Type
		if !c.Nullable {
			col += " NOT NULL"
		}
		cols = append(cols, col)
	}
	// The identity is pg_identify_object() output: schema qualified, and
	// quoted where it has to be.
	persistence := ""
	if table.IsUnlogged() {
		persistence = "UNLOGGED "
	}
	return "CREATE " + persistence + "TABLE IF NOT EXISTS " + table.Identity + " (" + strings.Join(cols, ", ") + ")"
}

func (a *ddlAdapter) newDDLQuery(schema, table, sql string) *query {
	return &query{
		schema: schema,
		table:  table,
		sql:    sql,
		isDDL:  true,
	}
}
