// Offline, explicitly operator-run first organization administrator bootstrap.
// This command does not migrate, provision native accounts, or start a server.
package main

import (
	"context"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"github.com/Tencent/WeKnora/internal/bankaccess"
	"gorm.io/driver/postgres"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
func run() error {
	engine := flag.String("driver", "sqlite", "sqlite or postgres; PostgreSQL DSN only via BANK_BOOTSTRAP_DSN")
	path := flag.String("sqlite", "", "existing, migrated SQLite database")
	tenant := flag.Uint64("tenant", 0, "verified native workspace identifier")
	username := flag.String("username", "", "exact native username of the approved, active Owner/Admin")
	apply := flag.Bool("apply", false, "apply a reviewed change (default: preview only)")
	rev := flag.Int64("expected-revision", -1, "revision printed by preview; required with -apply")
	flag.Parse()
	if flag.NArg() != 0 || *tenant == 0 || *username == "" || *apply && *rev < 0 {
		return fmt.Errorf("missing required flags; see -help")
	}
	var driver gorm.Dialector
	switch *engine {
	case "sqlite":
		if *path == "" {
			return fmt.Errorf("select an existing database with -sqlite")
		}
		p, e := filepath.Abs(*path)
		if e != nil {
			return fmt.Errorf("invalid SQLite path")
		}
		st, e := os.Stat(p)
		if e != nil || !st.Mode().IsRegular() {
			return fmt.Errorf("SQLite file missing or not a regular file")
		}
		mode := "ro"
		if *apply {
			mode = "rw"
		}
		uri := url.URL{Scheme: "file", Path: p}
		qs := url.Values{"mode": {mode}, "_busy_timeout": {"5000"}, "_foreign_keys": {"on"}}
		uri.RawQuery = qs.Encode()
		driver = sqlite.Open(uri.String())
	case "postgres":
		dsn := os.Getenv("BANK_BOOTSTRAP_DSN")
		if dsn == "" || *path != "" {
			return fmt.Errorf("select PostgreSQL with BANK_BOOTSTRAP_DSN only")
		}
		driver = postgres.Open(dsn)
	default:
		return fmt.Errorf("unsupported -driver")
	}
	db, e := gorm.Open(driver, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if e != nil {
		return fmt.Errorf("cannot connect to the selected database; no changes applied")
	}
	conn, e := db.DB()
	if e != nil {
		return fmt.Errorf("database unavailable")
	}
	defer conn.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	plan, e := bankaccess.New(db).BootstrapDirectory(ctx, *tenant, *username, *apply, *rev)
	if e != nil {
		return fmt.Errorf("not applied: %w", e)
	}
	if plan.Applied {
		fmt.Printf("Applied. Policy revision: %d\n", plan.Revision)
	} else {
		fmt.Printf("Preview only; no changes. Current policy revision: %d\n", plan.Revision)
	}
	return nil
}
