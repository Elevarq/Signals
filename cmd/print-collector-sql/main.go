// print-collector-sql prints the exact SQL of a registered collector by ID, so
// qualification fixtures (e.g. the #676 live replica-lag qualification) exercise
// the SHIPPED collector SQL without duplicating it — the fixture can never drift
// from the registry.
//
//	go run ./cmd/print-collector-sql mysql_replica_lag_v1
//
// Exit 0 prints the SQL (no trailing newline added beyond the SQL's own); exit 1
// if the ID is not found in any engine catalog.
package main

import (
	"fmt"
	"os"

	"github.com/elevarq/signals/internal/clickhouse"
	"github.com/elevarq/signals/internal/singlestore"
)

func main() {
	if len(os.Args) != 2 || os.Args[1] == "" {
		fmt.Fprintln(os.Stderr, "usage: print-collector-sql <collector-id>")
		os.Exit(2)
	}
	id := os.Args[1]

	sql := map[string]string{}
	for _, eng := range []string{"mysql", "mariadb", "singlestore"} {
		for _, c := range singlestore.CatalogFor(eng) {
			sql[c.ID] = c.SQL
		}
	}
	for _, c := range clickhouse.Catalog() {
		sql[c.ID] = c.SQL
	}

	s, ok := sql[id]
	if !ok {
		fmt.Fprintf(os.Stderr, "print-collector-sql: unknown collector id %q\n", id)
		os.Exit(1)
	}
	fmt.Print(s)
}
