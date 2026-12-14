package demo

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type DatasetState struct {
	Version     string
	SourceURL   string
	SourceSHA   string
	SeedSHA     string
	RecordCount int64
}

func (s DatasetState) Matches(sourceSHA, seedSHA string) bool {
	return s.SourceSHA == sourceSHA && s.SeedSHA == seedSHA
}

type Record struct {
	EntityType string
	EntityID   string
}

type ResetCounts map[string]int64

func CheckSchema(ctx context.Context, pool *pgxpool.Pool) error {
	required := []string{
		"disasters",
		"affected_areas",
		"affected_area_reports",
		"sos_requests",
		"command_centers",
		"relief_request_categories",
		"relief_requests",
		"demo_datasets",
		"demo_records",
	}

	var missing []string
	for _, table := range required {
		var exists bool
		if err := pool.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, "public."+table).Scan(&exists); err != nil {
			return fmt.Errorf("check database schema: %w", err)
		}
		if !exists {
			missing = append(missing, table)
		}
	}

	var postgis bool
	if err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_extension WHERE extname = 'postgis')`).Scan(&postgis); err != nil {
		return fmt.Errorf("check PostGIS extension: %w", err)
	}
	if len(missing) == 0 && postgis {
		return nil
	}

	details := "PostGIS extension is not installed"
	if len(missing) > 0 {
		details = "missing tables: " + strings.Join(missing, ", ")
		if !postgis {
			details += "; PostGIS extension is not installed"
		}
	}
	return fmt.Errorf("database schema is not ready (%s)\nrun `make migrate-up` first, then retry `make demo-setup`", details)
}

func ReadState(ctx context.Context, querier interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, datasetKey string) (*DatasetState, error) {
	var state DatasetState
	err := querier.QueryRow(ctx, `
		SELECT dataset_version, source_url, source_sha256, seed_sha256,
		       (SELECT COUNT(*) FROM demo_records r WHERE r.dataset_key = d.dataset_key)
		FROM demo_datasets d
		WHERE dataset_key = $1
	`, datasetKey).Scan(&state.Version, &state.SourceURL, &state.SourceSHA, &state.SeedSHA, &state.RecordCount)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read demo dataset state: %w", err)
	}
	return &state, nil
}

func AcquireLock(ctx context.Context, tx pgx.Tx, datasetKey string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1)::bigint)`, "demo-setup:"+datasetKey)
	if err != nil {
		return fmt.Errorf("acquire demo setup lock: %w", err)
	}
	return nil
}

func SaveDataset(ctx context.Context, tx pgx.Tx, dataset *Dataset, sourceURL, sourceSHA, metadataJSON string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO demo_datasets (
			dataset_key, dataset_version, source_url, source_sha256, seed_sha256, metadata
		)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb)
		ON CONFLICT (dataset_key) DO UPDATE SET
			dataset_version = EXCLUDED.dataset_version,
			source_url = EXCLUDED.source_url,
			source_sha256 = EXCLUDED.source_sha256,
			seed_sha256 = EXCLUDED.seed_sha256,
			applied_at = CURRENT_TIMESTAMP,
			metadata = EXCLUDED.metadata
	`, dataset.Manifest.Key, dataset.Manifest.Version, sourceURL, sourceSHA, dataset.SeedSHA256, metadataJSON)
	if err != nil {
		return fmt.Errorf("record demo dataset: %w", err)
	}
	return nil
}

func TrackRecords(ctx context.Context, tx pgx.Tx, datasetKey string, records []Record) error {
	for _, record := range records {
		if _, err := tx.Exec(ctx, `
			INSERT INTO demo_records (dataset_key, entity_type, entity_id)
			VALUES ($1, $2, $3)
			ON CONFLICT DO NOTHING
		`, datasetKey, record.EntityType, record.EntityID); err != nil {
			return fmt.Errorf("track demo record %s/%s: %w", record.EntityType, record.EntityID, err)
		}
	}
	return nil
}

func ResetDataset(ctx context.Context, tx pgx.Tx, datasetKey string) (ResetCounts, error) {
	counts := ResetCounts{}
	steps := []struct {
		entityType string
		query      string
	}{
		{"relief_request", `
			DELETE FROM relief_requests
			WHERE ref_id IN (
				SELECT entity_id::uuid FROM demo_records
				WHERE dataset_key = $1 AND entity_type = 'relief_request'
			)`},
		{"sos_request", `
			DELETE FROM sos_requests
			WHERE tracking_id IN (
				SELECT entity_id::uuid FROM demo_records
				WHERE dataset_key = $1 AND entity_type = 'sos_request'
			)`},
		{"affected_area_report", `
			DELETE FROM affected_area_reports
			WHERE ref_id IN (
				SELECT entity_id::uuid FROM demo_records
				WHERE dataset_key = $1 AND entity_type = 'affected_area_report'
			)`},
		{"affected_area", `
			DELETE FROM affected_areas
			WHERE ref_id IN (
				SELECT entity_id::uuid FROM demo_records
				WHERE dataset_key = $1 AND entity_type = 'affected_area'
			)`},
		{"relief_request_category", `
			DELETE FROM relief_request_categories
			WHERE id IN (
				SELECT entity_id::integer FROM demo_records
				WHERE dataset_key = $1 AND entity_type = 'relief_request_category'
			)`},
		{"command_center", `
			DELETE FROM command_centers
			WHERE id IN (
				SELECT entity_id::integer FROM demo_records
				WHERE dataset_key = $1 AND entity_type = 'command_center'
			)`},
		{"disaster", `
			DELETE FROM disasters
			WHERE ref_id IN (
				SELECT entity_id::uuid FROM demo_records
				WHERE dataset_key = $1 AND entity_type = 'disaster'
			)`},
	}

	for _, step := range steps {
		tag, err := tx.Exec(ctx, step.query, datasetKey)
		if err != nil {
			return counts, fmt.Errorf("delete demo %s: %w\nnon-demo rows may reference this demo data; remove those references and retry", step.entityType, err)
		}
		counts[step.entityType] = tag.RowsAffected()
	}

	if _, err := tx.Exec(ctx, `DELETE FROM demo_records WHERE dataset_key = $1`, datasetKey); err != nil {
		return counts, fmt.Errorf("delete demo records: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM demo_datasets WHERE dataset_key = $1`, datasetKey); err != nil {
		return counts, fmt.Errorf("delete demo dataset: %w", err)
	}
	return counts, nil
}
