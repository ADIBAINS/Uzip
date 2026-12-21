package main

import (
	"compress/gzip"
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5"
)

func migrate(ctx context.Context, databaseURL, directory string) error {
	conn, err := pgx.Connect(ctx, databaseURL)
	if err != nil {
		return fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	defer conn.Close(context.Background())

	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(context.Background())
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(686635382721321786)`); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS render_schema_migrations (version integer PRIMARY KEY)`); err != nil {
		return err
	}
	for i, files := range [][]string{{"001_initial.sql", "schema.sql"}, {"004_link_notifications.sql"}, {"005_api_key_auth.sql"}, {"006_activity.sql"}} {
		version := i + 1
		var applied bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM render_schema_migrations WHERE version = $1)`, version).Scan(&applied); err != nil {
			return err
		}
		if applied {
			continue
		}
		for _, name := range files {
			sql, err := os.ReadFile(filepath.Join(directory, name))
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, string(sql)); err != nil {
				return fmt.Errorf("apply %s: %w", name, err)
			}
		}
		if _, err := tx.Exec(ctx, `INSERT INTO render_schema_migrations VALUES ($1)`, version); err != nil {
			return err
		}
	}
	if os.Getenv("UZIP_DEMO_DATASET") == "devops-v1" {
		if err := seedDemo(ctx, tx, directory); err != nil {
			return fmt.Errorf("load Render demo: %w", err)
		}
	}
	return tx.Commit(ctx)
}

// Only the hosted sample workspace opts in. The advisory lock and transaction
// above cover the snapshot, replacement, click import and completion marker.
func seedDemo(ctx context.Context, tx pgx.Tx, directory string) error {
	// Schema migrations have positive versions. Keep optional fixtures separate.
	const datasetVersion = -1
	var done bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM render_schema_migrations WHERE version = $1)", datasetVersion).Scan(&done); err != nil || done {
		return err
	}
	for _, name := range []string{"demo.sql", "campaigns.sql"} {
		sql, err := os.ReadFile(filepath.Join(directory, name))
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
	}
	file, err := os.Open(filepath.Join(directory, "clicks.csv.gz"))
	if err != nil {
		return err
	}
	defer file.Close()
	reader, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer reader.Close()
	tag, err := tx.Conn().PgConn().CopyFrom(ctx, reader, `COPY render_import_clicks
		(event_id,tenant_id,link_id,occurred_at,visitor_id,country,device,browser,os,referrer)
		FROM STDIN WITH (FORMAT CSV)`)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return fmt.Errorf("empty traffic fixture")
	}
	// PostgreSQL requires INSERT for targets protected by row-level security.
	if _, err := tx.Exec(ctx, "INSERT INTO demo_clicks SELECT * FROM render_import_clicks"); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "INSERT INTO render_schema_migrations(version) VALUES($1)", datasetVersion)
	return err
}
