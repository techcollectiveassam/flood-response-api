package demo

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/config"
	"github.com/techcollectiveassam/flood-response-api/internal/pkg/database"
)

const seedEntityDisaster = "disaster"
const seedEntityArea = "affected_area"
const seedEntityReport = "affected_area_report"
const seedEntitySOS = "sos_request"
const seedEntityCategory = "relief_request_category"
const seedEntityRelief = "relief_request"
const seedEntityCommandCenter = "command_center"

func demoCreatedBy(dataset *Dataset) string {
	return "demo-setup:" + dataset.Manifest.Key
}

type reliefCategorySpec struct {
	Code        string
	Name        string
	Description string
}

var reliefCategories = []reliefCategorySpec{
	{"food", "Food", "Dry food packets and cooked meals for affected families."},
	{"water", "Water", "Drinking water and water purification support."},
	{"medical", "Medical Aid", "Medicines, first aid and medical evacuation support."},
	{"shelter", "Emergency Shelter", "Tarpaulins, blankets and temporary shelter materials."},
	{"boat", "Rescue Boat", "Boats and fuel for reaching stranded communities."},
	{"other", "Other Relief", "Sanitation, hygiene and other relief supplies."},
}

type areaStat struct {
	District     string
	GeometryJSON string
	Hectares     float64
	Latitude     float64
	Longitude    float64
}

func Run(ctx context.Context, opts Options) error {
	if err := opts.Validate(); err != nil {
		return err
	}
	if opts.Remove {
		return remove(ctx, opts)
	}
	if strings.EqualFold(opts.Environment, "production") && !opts.Force {
		return fmt.Errorf("refusing to seed demo data with APP_ENV=production; pass --force only if you are certain")
	}

	dataset, err := LoadDataset(opts.Dataset)
	if err != nil {
		return err
	}
	sourceURL := dataset.Manifest.Source.URL
	sourceSHA := dataset.Manifest.Source.SHA256
	if opts.DataURL != "" {
		sourceURL = opts.DataURL
	}
	if opts.SHA256 != "" {
		sourceSHA = opts.SHA256
	}

	out := opts.Out
	if opts.DryRun {
		return dryRun(ctx, opts, dataset, sourceURL, sourceSHA, out)
	}

	configuration, err := config.Load()
	if err != nil {
		return err
	}
	pool, err := database.New(configuration.Database)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := CheckSchema(ctx, pool); err != nil {
		return err
	}

	state, err := ReadState(ctx, pool, dataset.Manifest.Key)
	if err != nil {
		return err
	}
	if state != nil && state.Matches(sourceSHA, dataset.SeedSHA256) && state.RecordCount > 0 && !opts.Reset {
		fmt.Fprintf(out, "dataset %s is already applied; nothing to do\n", dataset.Manifest.Key)
		fmt.Fprintf(out, "use `make demo-reset` to remove and reseed it\n")
		return nil
	}
	if state != nil && !state.Matches(sourceSHA, dataset.SeedSHA256) && !opts.Reset {
		return fmt.Errorf("dataset changed (%s -> %s); run `make demo-reset` or pass --reset", shortSHA(state.SeedSHA), shortSHA(dataset.SeedSHA256))
	}

	fetcher := &Fetcher{MaxBytes: dataset.Manifest.Source.MaxBytes, Out: out}
	archivePath, cached, err := fetcher.Fetch(ctx, dataset.Manifest.Key, sourceURL, sourceSHA, opts.CacheDir)
	if err != nil {
		return err
	}
	if cached {
		fmt.Fprintf(out, "using cached dataset %s\n", archivePath)
	}
	shapefile, entry, err := ReadFloodPolygonsFromZip(archivePath)
	if err != nil {
		return err
	}
	cells := filterCells(shapefile.Polygons, dataset.Districts)
	if len(cells) == 0 {
		return fmt.Errorf("no flood polygons intersect the configured Assam districts")
	}
	fmt.Fprintf(out, "loaded %d flood polygons from %s (%d intersect Assam districts)\n", len(shapefile.Polygons), entry, len(cells))

	summary, err := seed(ctx, pool, dataset, opts, cells, sourceURL, sourceSHA)
	if err != nil {
		return err
	}
	summary.Print(out)
	return nil
}

// remove deletes only the rows tracked for the dataset. It deliberately does
// not download or parse the source archive, so demo data can be removed while
// offline or after a dataset manifest changes.
func remove(ctx context.Context, opts Options) error {
	configuration, err := config.Load()
	if err != nil {
		return err
	}
	pool, err := database.New(configuration.Database)
	if err != nil {
		return err
	}
	defer pool.Close()

	if err := CheckSchema(ctx, pool); err != nil {
		return err
	}

	tx, err := pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin demo removal transaction: %w", err)
	}
	defer tx.Rollback(context.Background())

	if err := AcquireLock(ctx, tx, opts.Dataset); err != nil {
		return err
	}
	state, err := ReadState(ctx, tx, opts.Dataset)
	if err != nil {
		return err
	}
	if state == nil {
		fmt.Fprintf(opts.Out, "no demo data is tracked for %s; nothing to remove\n", opts.Dataset)
		return nil
	}

	counts, err := ResetDataset(ctx, tx, opts.Dataset)
	if err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit demo removal: %w", err)
	}

	printRemoval(opts.Out, opts.Dataset, counts)
	return nil
}

func dryRun(ctx context.Context, opts Options, dataset *Dataset, sourceURL, sourceSHA string, out io.Writer) error {
	fetcher := &Fetcher{MaxBytes: dataset.Manifest.Source.MaxBytes, Out: out}
	archivePath, cached, err := fetcher.Fetch(ctx, dataset.Manifest.Key, sourceURL, sourceSHA, opts.CacheDir)
	if err != nil {
		return err
	}
	if cached {
		fmt.Fprintf(out, "using cached dataset %s\n", archivePath)
	}
	shapefile, entry, err := ReadFloodPolygonsFromZip(archivePath)
	if err != nil {
		return err
	}
	cells := filterCells(shapefile.Polygons, dataset.Districts)
	fmt.Fprintf(out, "dry run: dataset=%s version=%s\n", dataset.Manifest.Key, dataset.Manifest.Version)
	fmt.Fprintf(out, "dry run: source=%s\n", sourceURL)
	fmt.Fprintf(out, "dry run: seed_sha256=%s\n", dataset.SeedSHA256)
	fmt.Fprintf(out, "dry run: %d flood polygons from %s, %d intersect Assam districts\n", len(shapefile.Polygons), entry, len(cells))
	fmt.Fprintf(out, "dry run: no database changes were made\n")
	return nil
}

func seed(ctx context.Context, pool *pgxpool.Pool, dataset *Dataset, opts Options, cells []Polygon, sourceURL, sourceSHA string) (*Summary, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin demo setup transaction: %w", err)
	}
	defer tx.Rollback(context.Background())

	if err := AcquireLock(ctx, tx, dataset.Manifest.Key); err != nil {
		return nil, err
	}

	state, err := ReadState(ctx, tx, dataset.Manifest.Key)
	if err != nil {
		return nil, err
	}
	resetCounts := ResetCounts{}
	switch {
	case state != nil && state.Matches(sourceSHA, dataset.SeedSHA256) && state.RecordCount > 0 && !opts.Reset:
		return nil, fmt.Errorf("dataset %s was applied by another process while this command was downloading", dataset.Manifest.Key)
	case state != nil && !state.Matches(sourceSHA, dataset.SeedSHA256) && !opts.Reset:
		return nil, fmt.Errorf("dataset changed while this command was running; run `make demo-reset` or pass --reset")
	case state != nil:
		resetCounts, err = ResetDataset(ctx, tx, dataset.Manifest.Key)
		if err != nil {
			return nil, err
		}
	}

	records := make([]Record, 0, 128)
	startsAt := dataset.StartsAt()
	endsAt := dataset.EndsAt()

	disasterRefID := DemoID(dataset.Manifest.Key, seedEntityDisaster, "root")
	var disasterID int32
	err = tx.QueryRow(ctx, `
		INSERT INTO disasters (ref_id, name, description, type, status, starts_at, ends_at, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $6, $6)
		RETURNING id
	`, disasterRefID, dataset.Manifest.Disaster.Name, dataset.Manifest.Disaster.Description,
		dataset.Manifest.Disaster.Type, dataset.Manifest.Disaster.Status, startsAt, endsAt).Scan(&disasterID)
	if err != nil {
		return nil, fmt.Errorf("insert demo disaster: %w", err)
	}
	records = append(records, Record{seedEntityDisaster, disasterRefID.String()})

	categoryIDs := make(map[string]int32, len(reliefCategories))
	for _, category := range reliefCategories {
		var categoryID int32
		metadata := fmt.Sprintf(`{"demo":true,"dataset":%q}`, dataset.Manifest.Key)
		err := tx.QueryRow(ctx, `
			INSERT INTO relief_request_categories (
				disaster_id, code, name, description, metadata, is_active, created_at, updated_at
			)
			VALUES ($1, $2, $3, $4, $5::jsonb, TRUE, $6, $6)
			RETURNING id
		`, disasterID, category.Code, category.Name, category.Description, metadata, startsAt).Scan(&categoryID)
		if err != nil {
			return nil, fmt.Errorf("insert demo relief category %s: %w", category.Code, err)
		}
		categoryIDs[category.Code] = categoryID
		records = append(records, Record{seedEntityCategory, strconv.Itoa(int(categoryID))})
	}

	var commandCenterID int32
	err = tx.QueryRow(ctx, `
		INSERT INTO command_centers (
			disaster_id, name, type, description, contact_person, contact_mobile, contact_email, created_at, updated_at
		)
		VALUES ($1, $2, 'government', $3, $4, $5, $6, $7, $8)
		RETURNING id
	`, disasterID,
		"[DEMO] Assam State Emergency Operations Centre",
		"[DEMO] State-level coordination centre for the 2022 Assam flood response. Historical demonstration data.",
		"Control Room Duty Officer",
		fakeMobile(1),
		"assam-eoc@example.invalid",
		startsAt, endsAt).Scan(&commandCenterID)
	if err != nil {
		return nil, fmt.Errorf("insert demo command center: %w", err)
	}
	records = append(records, Record{seedEntityCommandCenter, strconv.Itoa(int(commandCenterID))})

	if err := prepareAreaClips(ctx, tx, dataset, cells); err != nil {
		return nil, err
	}
	stats, err := computeAreaStats(ctx, tx, dataset)
	if err != nil {
		return nil, err
	}
	if len(stats) == 0 {
		return nil, fmt.Errorf("no district has at least %.0f hectares of flooding", dataset.Manifest.MinAreaHectares)
	}

	areas, records, plan, err := insertAreas(ctx, tx, dataset, disasterID, stats, records)
	if err != nil {
		return nil, err
	}
	records, err = insertSyntheticRecords(ctx, tx, dataset, disasterID, areas, plan, records)
	if err != nil {
		return nil, err
	}

	counts, err := validateSeed(ctx, tx, disasterID, areas, plan)
	if err != nil {
		return nil, err
	}
	if counts.Categories != len(reliefCategories) || counts.CommandCenters != 1 {
		return nil, fmt.Errorf("demo setup validation failed: categories=%d command_centers=%d", counts.Categories, counts.CommandCenters)
	}

	metadata, err := json.Marshal(map[string]any{
		"disaster_ref_id": disasterRefID.String(),
		"attribution":     dataset.Manifest.Attribution,
		"counts":          counts,
	})
	if err != nil {
		return nil, fmt.Errorf("encode demo metadata: %w", err)
	}
	if err := SaveDataset(ctx, tx, dataset, sourceURL, sourceSHA, string(metadata)); err != nil {
		return nil, err
	}
	if err := TrackRecords(ctx, tx, dataset.Manifest.Key, records); err != nil {
		return nil, err
	}

	var tracked int64
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM demo_records WHERE dataset_key = $1`, dataset.Manifest.Key).Scan(&tracked); err != nil {
		return nil, fmt.Errorf("validate demo registry: %w", err)
	}
	if tracked != int64(len(records)) {
		return nil, fmt.Errorf("demo registry validation failed: tracked %d of %d records", tracked, len(records))
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit demo setup: %w", err)
	}

	return &Summary{
		DatasetKey:     dataset.Manifest.Key,
		DatasetVersion: dataset.Manifest.Version,
		DisasterName:   dataset.Manifest.Disaster.Name,
		DisasterRefID:  disasterRefID.String(),
		StartsAt:       startsAt,
		EndsAt:         endsAt,
		SourceURL:      sourceURL,
		SourceSHA:      sourceSHA,
		SeedSHA:        dataset.SeedSHA256,
		Counts:         counts,
		ResetCounts:    resetCounts,
	}, nil
}

func insertAreas(ctx context.Context, tx pgx.Tx, dataset *Dataset, disasterID int32, stats []areaStat, records []Record) ([]AreaSeed, []Record, *SyntheticPlan, error) {
	startsAt := dataset.StartsAt()
	areas := make([]AreaSeed, 0, len(stats))
	verificationCycle := []string{"verified", "investigating", "reported"}
	for i, stat := range stats {
		areaKey := slugify(stat.District)
		refID := DemoID(dataset.Manifest.Key, seedEntityArea, areaKey)
		severity := dataset.Manifest.SeverityFor(stat.Hectares)
		verification := verificationCycle[i%len(verificationCycle)]
		createdAt := startsAt.Add(24*time.Hour + time.Duration(i)*6*time.Hour)
		var verifiedAt *time.Time
		if verification == "verified" {
			value := createdAt.Add(12 * time.Hour)
			verifiedAt = &value
		}
		description := fmt.Sprintf("[DEMO] %s flood zone. %s hectares inundated in the 21 June 2022 EOS-RS Sentinel-1 flood proxy map.",
			stat.District, formatThousands(stat.Hectares))

		var areaID int64
		err := tx.QueryRow(ctx, `
			INSERT INTO affected_areas (
				ref_id, description, disaster_id, location, geom, latitude, longitude,
				severity, verification_status, centroid, report_count, created_at, verified_at, updated_at
			)
			VALUES (
				$1, $2, $3, $4, ST_SetSRID(ST_GeomFromGeoJSON($5), 4326), $6, $7,
				$8, $9, ST_SetSRID(ST_MakePoint($7, $6), 4326), 0, $10, $11, $10
			)
			RETURNING id
		`, refID, description, disasterID, stat.District+", Assam", stat.GeometryJSON,
			stat.Latitude, stat.Longitude, severity, verification, createdAt, verifiedAt).Scan(&areaID)
		if err != nil {
			return nil, records, nil, fmt.Errorf("insert demo affected area %s: %w", stat.District, err)
		}
		records = append(records, Record{seedEntityArea, refID.String()})

		points, err := samplePoints(ctx, tx, areaID, dataset.Manifest.Generation.PointsPerArea, 100000+i*7919)
		if err != nil {
			return nil, records, nil, fmt.Errorf("sample points for %s: %w", stat.District, err)
		}
		if len(points) == 0 {
			points = []Point{{Lon: stat.Longitude, Lat: stat.Latitude}}
		}
		areas = append(areas, AreaSeed{
			Key:          areaKey,
			District:     stat.District,
			RefID:        refID,
			ID:           areaID,
			Hectares:     stat.Hectares,
			Severity:     severity,
			Verification: verification,
			CreatedAt:    createdAt,
			VerifiedAt:   verifiedAt,
			Points:       points,
		})
	}

	plan, err := BuildSyntheticPlan(dataset, areas)
	if err != nil {
		return nil, records, nil, err
	}
	return areas, records, plan, nil
}

func insertSyntheticRecords(ctx context.Context, tx pgx.Tx, dataset *Dataset, disasterID int32, areas []AreaSeed, plan *SyntheticPlan, records []Record) ([]Record, error) {
	for _, report := range plan.Reports {
		payload, err := json.Marshal(report.Location)
		if err != nil {
			return records, fmt.Errorf("encode report location: %w", err)
		}
		_, err = tx.Exec(ctx, `
			INSERT INTO affected_area_reports (
				ref_id, area_id, description, location_payload, severity, reporter_name,
				reporter_mobile, created_at
			)
			VALUES ($1, $2, $3, $4::jsonb, $5, $6, $7, $8)
		`, report.RefID, areas[report.AreaIndex].ID, report.Description, string(payload),
			report.Severity, report.ReporterName, report.ReporterMobile, report.CreatedAt)
		if err != nil {
			return records, fmt.Errorf("insert demo affected-area report: %w", err)
		}
		records = append(records, Record{seedEntityReport, report.RefID.String()})
	}

	for i, area := range areas {
		_, err := tx.Exec(ctx, `
			UPDATE affected_areas SET report_count = $2, updated_at = $3 WHERE id = $1
		`, area.ID, plan.ReportCounts[i], area.CreatedAt)
		if err != nil {
			return records, fmt.Errorf("update demo affected-area report count: %w", err)
		}
	}

	for _, sos := range plan.SOS {
		_, err := tx.Exec(ctx, `
			INSERT INTO sos_requests (
				tracking_id, disaster_id, geom, reporter_mobile, message, status,
				report_count, created_at, updated_at
			)
			VALUES (
				$1, $2, ST_SetSRID(ST_MakePoint($3, $4), 4326), $5, $6, $7, $8, $9, $10
			)
		`, sos.TrackingID, disasterID, sos.Location.Lon, sos.Location.Lat,
			sos.ReporterMobile, sos.Message, sos.Status, sos.ReportCount, sos.CreatedAt, sos.UpdatedAt)
		if err != nil {
			return records, fmt.Errorf("insert demo SOS request: %w", err)
		}
		records = append(records, Record{seedEntitySOS, sos.TrackingID.String()})
	}

	categoryIDs, err := loadCategoryIDs(ctx, tx, disasterID)
	if err != nil {
		return records, err
	}
	for _, relief := range plan.Relief {
		categoryID, ok := categoryIDs[relief.CategoryCode]
		if !ok {
			return records, fmt.Errorf("demo relief category %q was not inserted", relief.CategoryCode)
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO relief_requests (
				ref_id, disaster_id, category_id, description, urgency, status, people_count,
				location, address, contact_mobile, requester_name, created_by, created_at, updated_at
			)
			VALUES (
				$1, $2, $3, $4, $5, $6, $7,
				ST_SetSRID(ST_MakePoint($8, $9), 4326)::geography,
				$10, $11, $12, $13, $14, $15
			)
		`, relief.RefID, disasterID, categoryID, relief.Description, relief.Urgency,
			relief.Status, relief.PeopleCount, relief.Location.Lon, relief.Location.Lat,
			relief.Address, relief.ContactMobile, relief.RequesterName, demoCreatedBy(dataset),
			relief.CreatedAt, relief.UpdatedAt)
		if err != nil {
			return records, fmt.Errorf("insert demo relief request: %w", err)
		}
		records = append(records, Record{seedEntityRelief, relief.RefID.String()})
	}
	return records, nil
}

// prepareAreaClips intersects every flood cell with the real district
// polygons in PostGIS. Clipping individual cells is substantially faster than
// intersecting one nationwide multipolygon with each district in turn, and it
// keeps only the parts of the flood mask that fall inside Assam.
func prepareAreaClips(ctx context.Context, tx pgx.Tx, dataset *Dataset, cells []Polygon) error {
	if _, err := tx.Exec(ctx, `CREATE TEMP TABLE demo_flood_cells (geom geometry(Geometry, 4326)) ON COMMIT DROP`); err != nil {
		return fmt.Errorf("create temporary flood table: %w", err)
	}

	const batchSize = 500
	for start := 0; start < len(cells); start += batchSize {
		end := start + batchSize
		if end > len(cells) {
			end = len(cells)
		}
		wkts := make([]string, end-start)
		for i, cell := range cells[start:end] {
			wkts[i] = cell.WKT()
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO demo_flood_cells (geom)
			SELECT CASE WHEN ST_IsValid(g) THEN g ELSE ST_MakeValid(g) END
			FROM (SELECT ST_GeomFromText(wkt, 4326) AS g FROM unnest($1::text[]) AS wkt) AS source
		`, wkts)
		if err != nil {
			return fmt.Errorf("insert flood polygons (batch %d): %w", start/batchSize+1, err)
		}
	}
	if _, err := tx.Exec(ctx, `CREATE INDEX ON demo_flood_cells USING GIST (geom)`); err != nil {
		return fmt.Errorf("index flood cells: %w", err)
	}

	type districtGeometry struct {
		Name string          `json:"name"`
		Geom json.RawMessage `json:"geom"`
	}
	districts := make([]districtGeometry, 0, len(dataset.Districts))
	for _, district := range dataset.Districts {
		districts = append(districts, districtGeometry{Name: district.Name, Geom: district.Geometry})
	}
	rawDistricts, err := json.Marshal(districts)
	if err != nil {
		return fmt.Errorf("encode district geometries: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE demo_districts ON COMMIT DROP AS
		SELECT name,
		       ST_CollectionExtract(
		           ST_MakeValid(ST_SetSRID(ST_GeomFromGeoJSON(geom), 4326)), 3
		       ) AS geom
		FROM jsonb_to_recordset($1::jsonb) AS x(name text, geom jsonb)
	`, string(rawDistricts)); err != nil {
		return fmt.Errorf("load district geometries: %w", err)
	}
	if _, err := tx.Exec(ctx, `CREATE INDEX ON demo_districts USING GIST (geom)`); err != nil {
		return fmt.Errorf("index district geometries: %w", err)
	}

	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE demo_area_clips ON COMMIT DROP AS
		SELECT d.name,
		       ST_CollectionExtract(
		           ST_MakeValid(ST_Intersection(c.geom, d.geom)), 3
		       ) AS geom
		FROM demo_flood_cells c
		JOIN demo_districts d ON ST_Intersects(c.geom, d.geom)
	`); err != nil {
		return fmt.Errorf("clip flood cells to districts: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM demo_area_clips WHERE geom IS NULL OR ST_IsEmpty(geom)`); err != nil {
		return fmt.Errorf("discard empty flood clips: %w", err)
	}
	if _, err := tx.Exec(ctx, `ANALYZE demo_area_clips`); err != nil {
		return fmt.Errorf("analyze flood clips: %w", err)
	}
	if _, err := tx.Exec(ctx, `DROP TABLE demo_flood_cells`); err != nil {
		return fmt.Errorf("drop temporary flood cells: %w", err)
	}
	if _, err := tx.Exec(ctx, `DROP TABLE demo_districts`); err != nil {
		return fmt.Errorf("drop temporary districts: %w", err)
	}

	var clips int64
	if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM demo_area_clips`).Scan(&clips); err != nil {
		return fmt.Errorf("count flood clips: %w", err)
	}
	if clips == 0 {
		return fmt.Errorf("no flood polygons intersect the configured districts")
	}
	return nil
}

func computeAreaStats(ctx context.Context, tx pgx.Tx, dataset *Dataset) ([]areaStat, error) {
	rows, err := tx.Query(ctx, `
		WITH district_union AS (
			SELECT name,
			       ST_CollectionExtract(
			           ST_MakeValid(ST_SimplifyPreserveTopology(ST_Union(geom), 0.0005)), 3
			       ) AS geom
			FROM demo_area_clips
			GROUP BY name
		),
		usable AS (
			SELECT name, geom, ST_Area(geom::geography) / 10000.0 AS hectares
			FROM district_union
			WHERE geom IS NOT NULL
			  AND NOT ST_IsEmpty(geom)
			  AND ST_GeometryType(geom) IN ('ST_Polygon', 'ST_MultiPolygon')
		)
		SELECT name, ST_AsGeoJSON(geom, 6)::text, hectares,
		       ST_Y(ST_Centroid(geom)), ST_X(ST_Centroid(geom))
		FROM usable
		WHERE hectares >= $1
		ORDER BY hectares DESC, name
		LIMIT $2
	`, dataset.Manifest.MinAreaHectares, dataset.Manifest.MaxAffectedAreas)
	if err != nil {
		return nil, fmt.Errorf("clip and measure flood polygons: %w", err)
	}
	defer rows.Close()

	stats := make([]areaStat, 0, len(dataset.Districts))
	for rows.Next() {
		var stat areaStat
		if err := rows.Scan(&stat.District, &stat.GeometryJSON, &stat.Hectares, &stat.Latitude, &stat.Longitude); err != nil {
			return nil, fmt.Errorf("read flood area statistics: %w", err)
		}
		stats = append(stats, stat)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read flood area statistics: %w", err)
	}
	return stats, nil
}

func samplePoints(ctx context.Context, tx pgx.Tx, areaID int64, count, seed int) ([]Point, error) {
	rows, err := tx.Query(ctx, `
		SELECT ST_X(d.geom), ST_Y(d.geom)
		FROM affected_areas a
		CROSS JOIN LATERAL ST_Dump(ST_GeneratePoints(a.geom, $2::integer, $3::integer)) AS d
		WHERE a.id = $1
	`, areaID, count, seed)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var points []Point
	for rows.Next() {
		var point Point
		if err := rows.Scan(&point.Lon, &point.Lat); err != nil {
			return nil, err
		}
		points = append(points, point)
	}
	return points, rows.Err()
}

func loadCategoryIDs(ctx context.Context, tx pgx.Tx, disasterID int32) (map[string]int32, error) {
	rows, err := tx.Query(ctx, `
		SELECT code, id FROM relief_request_categories
		WHERE disaster_id = $1 AND deleted_at IS NULL
	`, disasterID)
	if err != nil {
		return nil, fmt.Errorf("load demo relief categories: %w", err)
	}
	defer rows.Close()

	ids := make(map[string]int32, len(reliefCategories))
	for rows.Next() {
		var code string
		var id int32
		if err := rows.Scan(&code, &id); err != nil {
			return nil, err
		}
		ids[code] = id
	}
	return ids, rows.Err()
}

func validateSeed(ctx context.Context, tx pgx.Tx, disasterID int32, areas []AreaSeed, plan *SyntheticPlan) (Counts, error) {
	var counts Counts
	err := tx.QueryRow(ctx, `
		SELECT
			(SELECT COUNT(*) FROM affected_areas WHERE disaster_id = $1),
			(SELECT COUNT(*) FROM affected_area_reports r
			 JOIN affected_areas a ON a.id = r.area_id WHERE a.disaster_id = $1),
			(SELECT COUNT(*) FROM sos_requests WHERE disaster_id = $1),
			(SELECT COUNT(*) FROM relief_requests WHERE disaster_id = $1),
			(SELECT COUNT(*) FROM relief_request_categories WHERE disaster_id = $1 AND deleted_at IS NULL),
			(SELECT COUNT(*) FROM command_centers WHERE disaster_id = $1)
	`, disasterID).Scan(&counts.Areas, &counts.Reports, &counts.SOS, &counts.Relief,
		&counts.Categories, &counts.CommandCenters)
	if err != nil {
		return counts, fmt.Errorf("validate demo seed: %w", err)
	}
	if counts.Areas != len(areas) {
		return counts, fmt.Errorf("expected %d affected areas, found %d", len(areas), counts.Areas)
	}
	if counts.Reports != len(plan.Reports) {
		return counts, fmt.Errorf("expected %d affected-area reports, found %d", len(plan.Reports), counts.Reports)
	}
	if counts.SOS != len(plan.SOS) {
		return counts, fmt.Errorf("expected %d SOS requests, found %d", len(plan.SOS), counts.SOS)
	}
	if counts.Relief != len(plan.Relief) {
		return counts, fmt.Errorf("expected %d relief requests, found %d", len(plan.Relief), counts.Relief)
	}
	var invalid int64
	if err := tx.QueryRow(ctx, `
		SELECT COUNT(*) FROM affected_areas
		WHERE disaster_id = $1 AND (geom IS NULL OR ST_IsEmpty(geom) OR NOT ST_IsValid(geom))
	`, disasterID).Scan(&invalid); err != nil {
		return counts, fmt.Errorf("validate affected-area geometry: %w", err)
	}
	if invalid != 0 {
		return counts, fmt.Errorf("validation failed: %d affected areas have invalid geometry", invalid)
	}
	return counts, nil
}

func filterCells(polygons []Polygon, districts []District) []Polygon {
	cells := make([]Polygon, 0, len(polygons))
	for _, polygon := range polygons {
		bbox := polygon.Bounds()
		for _, district := range districts {
			if bbox.Intersects(district.BBox) {
				cells = append(cells, polygon)
				break
			}
		}
	}
	return cells
}

func slugify(value string) string {
	var builder strings.Builder
	builder.Grow(len(value))
	lastDash := false
	for _, r := range strings.ToLower(value) {
		switch {
		case (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9'):
			builder.WriteRune(r)
			lastDash = false
		default:
			if !lastDash && builder.Len() > 0 {
				builder.WriteByte('-')
				lastDash = true
			}
		}
	}
	result := strings.Trim(builder.String(), "-")
	if result == "" {
		return "unknown"
	}
	return result
}

func formatThousands(value float64) string {
	raw := fmt.Sprintf("%.0f", value)
	var builder strings.Builder
	for i, r := range raw {
		if i > 0 && (len(raw)-i)%3 == 0 {
			builder.WriteByte(',')
		}
		builder.WriteRune(r)
	}
	return builder.String()
}

func shortSHA(value string) string {
	if len(value) <= 12 {
		return value
	}
	return value[:12]
}
