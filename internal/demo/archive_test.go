package demo

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadFloodPolygonsFromZip(t *testing.T) {
	shapefile := buildTestShapefile(t, testRecord{
		shapeType: 5,
		parts:     [][]Point{testRing(89, 25, 90, 26)},
	})
	inner := buildTestZip(t,
		zipEntry{name: "EOS_20220621.shp", data: shapefile},
		zipEntry{name: "EOS_20220621.dbf", data: []byte("ignored")},
	)
	outer := buildTestZip(t,
		zipEntry{name: "readme.txt", data: []byte("metadata")},
		zipEntry{name: "EOS_20220621_SHP.zip", data: inner},
	)

	path := filepath.Join(t.TempDir(), "source.zip")
	if err := os.WriteFile(path, outer, 0o644); err != nil {
		t.Fatalf("WriteFile() error = %v", err)
	}

	parsed, entry, err := ReadFloodPolygonsFromZip(path)
	if err != nil {
		t.Fatalf("ReadFloodPolygonsFromZip() error = %v", err)
	}
	if entry != "EOS_20220621.shp" {
		t.Errorf("entry = %q, want EOS_20220621.shp", entry)
	}
	if len(parsed.Polygons) != 1 {
		t.Errorf("polygons = %d, want 1", len(parsed.Polygons))
	}
}

func TestReadFloodPolygonsFromZipRejectsMalformedArchives(t *testing.T) {
	shapefile := buildTestShapefile(t, testRecord{
		shapeType: 5,
		parts:     [][]Point{testRing(89, 25, 90, 26)},
	})
	validInner := buildTestZip(t, zipEntry{name: "flood.shp", data: shapefile})

	tests := []struct {
		name  string
		outer []byte
		want  string
	}{
		{
			name:  "not a zip",
			outer: []byte("not a zip"),
			want:  "open source archive",
		},
		{
			name:  "no nested shapefile zip",
			outer: buildTestZip(t, zipEntry{name: "readme.txt", data: []byte("nothing")}),
			want:  "nested",
		},
		{
			name: "two nested shapefile zips",
			outer: buildTestZip(t,
				zipEntry{name: "one_SHP.zip", data: validInner},
				zipEntry{name: "two_shp.zip", data: validInner},
			),
			want: "more than one",
		},
		{
			name: "nested zip has no shapefile",
			outer: buildTestZip(t, zipEntry{
				name: "flood_SHP.zip",
				data: buildTestZip(t, zipEntry{name: "flood.dbf", data: []byte("attributes")}),
			}),
			want: "does not contain a .shp",
		},
		{
			name: "nested zip has two shapefiles",
			outer: buildTestZip(t, zipEntry{
				name: "flood_SHP.zip",
				data: buildTestZip(t,
					zipEntry{name: "one.shp", data: shapefile},
					zipEntry{name: "two.shp", data: shapefile},
				),
			}),
			want: "more than one .shp",
		},
		{
			name: "invalid shapefile",
			outer: buildTestZip(t, zipEntry{
				name: "flood_SHP.zip",
				data: buildTestZip(t, zipEntry{name: "flood.shp", data: []byte("broken")}),
			}),
			want: "parse .shp",
		},
		{
			name: "invalid nested zip",
			outer: buildTestZip(t, zipEntry{
				name: "flood_SHP.zip",
				data: []byte("broken"),
			}),
			want: "open nested shapefile zip",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "source.zip")
			if err := os.WriteFile(path, tc.outer, 0o644); err != nil {
				t.Fatalf("WriteFile() error = %v", err)
			}
			_, _, err := ReadFloodPolygonsFromZip(path)
			if err == nil {
				t.Fatal("ReadFloodPolygonsFromZip() error = nil, want an error")
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.want)) {
				t.Errorf("ReadFloodPolygonsFromZip() error = %q, want it to contain %q", err, tc.want)
			}
		})
	}
}

type zipEntry struct {
	name string
	data []byte
}

func buildTestZip(t *testing.T, entries ...zipEntry) []byte {
	t.Helper()

	var buffer bytes.Buffer
	writer := zip.NewWriter(&buffer)
	for _, entry := range entries {
		file, err := writer.Create(entry.name)
		if err != nil {
			t.Fatalf("create zip entry %q: %v", entry.name, err)
		}
		if _, err := file.Write(entry.data); err != nil {
			t.Fatalf("write zip entry %q: %v", entry.name, err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatalf("close zip writer: %v", err)
	}
	return buffer.Bytes()
}
