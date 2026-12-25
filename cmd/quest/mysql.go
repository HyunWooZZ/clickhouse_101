package main

import (
	"context"
	dbsql "database/sql"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"

	"clickhouse101/internal/lab"
	"clickhouse101/internal/quest"
)

// upShop starts MySQL with the web shop, and the lab's ClickHouse next to it.
func upShop(ctx context.Context, s *lab.Server) error {
	if err := quest.OpenShop(ctx, s); err != nil {
		return err
	}
	fmt.Println("🟢 MySQL and ClickHouse are up. Ask the shop with: quest mysql -q \"...\"")
	return nil
}

// shopSQL runs statements in the web shop's MySQL and prints what they return.
func shopSQL(root string, args []string) error {
	if len(args) != 2 || args[0] != "-q" {
		return errors.New(`usage: quest mysql -q "SELECT ..."`)
	}
	ctx := context.Background()
	m := lab.New(root).MySQL()
	if !m.Running() {
		return errors.New("the shop's MySQL is down: quest up --mysql starts it")
	}
	db, err := m.Open()
	if err != nil {
		return err
	}
	defer db.Close()
	rows, err := db.QueryContext(ctx, args[1])
	if err != nil {
		return err
	}
	defer rows.Close()
	for {
		if err := printRows(os.Stdout, rows); err != nil {
			return err
		}
		if !rows.NextResultSet() {
			return rows.Err()
		}
	}
}

// printRows prints a result as a table. A value of several lines, such as from
// SHOW CREATE TABLE, does not fit into one: it is printed as it is.
func printRows(out io.Writer, rows *dbsql.Rows) error {
	names, err := rows.Columns()
	if err != nil || len(names) == 0 {
		return err
	}
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, strings.Join(names, "\t"))
	values, into := make([]dbsql.NullString, len(names)), make([]any, len(names))
	for i := range values {
		into[i] = &values[i]
	}
	for rows.Next() {
		if err := rows.Scan(into...); err != nil {
			return err
		}
		line := make([]string, len(values))
		for i, v := range values {
			if line[i] = v.String; !v.Valid {
				line[i] = "NULL"
			}
			if strings.Contains(line[i], "\n") {
				_, err := fmt.Fprintln(out, line[i])
				return err
			}
		}
		fmt.Fprintln(tw, strings.Join(line, "\t"))
	}
	if err := rows.Err(); err != nil {
		return err
	}
	return tw.Flush()
}
