package demo

import (
	"encoding/binary"
	"math"
	"strings"
	"testing"
)

func TestParseShapefilePolygonWithHole(t *testing.T) {
	outer := testRing(0, 0, 1, 1)
	hole := testHoleRing(0.25, 0.25, 0.75, 0.75)

	shapefile, err := ParseShapefile(buildTestShapefile(t, testRecord{
		shapeType: 5,
		parts:     [][]Point{outer, hole},
	}))
	if err != nil {
		t.Fatalf("ParseShapefile() error = %v", err)
	}

	if shapefile.RecordCount != 1 {
		t.Errorf("record count = %d, want 1", shapefile.RecordCount)
	}
	if len(shapefile.Polygons) != 1 {
		t.Fatalf("polygons = %d, want 1", len(shapefile.Polygons))
	}
	polygon := shapefile.Polygons[0]
	if len(polygon.Exterior) != 5 {
		t.Errorf("exterior points = %d, want 5", len(polygon.Exterior))
	}
	if len(polygon.Holes) != 1 {
		t.Fatalf("holes = %d, want 1", len(polygon.Holes))
	}

	wkt := polygon.WKT()
	if !strings.Contains(wkt, "),(0.250000 0.250000") {
		t.Errorf("WKT does not contain a hole ring: %s", wkt)
	}
	if !strings.Contains(wkt, "0.750000 0.750000") {
		t.Errorf("WKT does not contain the hole closing point: %s", wkt)
	}
}

func TestParseShapefileMultipleExteriorsAndHolePlacement(t *testing.T) {
	large := testRing(0, 0, 10, 10)
	small := testRing(2, 2, 4, 4)
	hole := testHoleRing(2.5, 2.5, 3.5, 3.5)

	shapefile, err := ParseShapefile(buildTestShapefile(t, testRecord{
		shapeType: 5,
		parts:     [][]Point{large, small, hole},
	}))
	if err != nil {
		t.Fatalf("ParseShapefile() error = %v", err)
	}
	if len(shapefile.Polygons) != 2 {
		t.Fatalf("polygons = %d, want 2", len(shapefile.Polygons))
	}
	if len(shapefile.Polygons[0].Holes) != 0 {
		t.Errorf("large polygon holes = %d, want 0", len(shapefile.Polygons[0].Holes))
	}
	if len(shapefile.Polygons[1].Holes) != 1 {
		t.Errorf("small polygon holes = %d, want 1", len(shapefile.Polygons[1].Holes))
	}
}

func TestParseShapefileSkipsNullRecords(t *testing.T) {
	shapefile, err := ParseShapefile(buildTestShapefile(t,
		testRecord{shapeType: 0},
		testRecord{shapeType: 5, parts: [][]Point{testRing(0, 0, 1, 1)}},
	))
	if err != nil {
		t.Fatalf("ParseShapefile() error = %v", err)
	}
	if shapefile.RecordCount != 2 {
		t.Errorf("record count = %d, want 2", shapefile.RecordCount)
	}
	if len(shapefile.Polygons) != 1 {
		t.Errorf("polygons = %d, want 1", len(shapefile.Polygons))
	}
}

func TestParseShapefileRoundsWKT(t *testing.T) {
	polygon := Polygon{Exterior: Ring{
		{Lon: 89.123456789, Lat: 26.987654321},
		{Lon: 89.2, Lat: 26.987654321},
		{Lon: 89.2, Lat: 27},
		{Lon: 89.123456789, Lat: 27},
		{Lon: 89.123456789, Lat: 26.987654321},
	}}
	wkt := polygon.WKT()
	if !strings.Contains(wkt, "89.123457 26.987654") {
		t.Errorf("WKT = %s, want six decimal places", wkt)
	}
}

func TestParseShapefileRejectsMalformedInput(t *testing.T) {
	valid := buildTestShapefile(t, testRecord{
		shapeType: 5,
		parts:     [][]Point{testRing(0, 0, 1, 1)},
	})

	tests := []struct {
		name   string
		data   []byte
		mutate func([]byte) []byte
		want   string
	}{
		{
			name: "short header",
			data: []byte("not a shapefile"),
			want: "shorter than",
		},
		{
			name: "bad file code",
			data: valid,
			mutate: func(data []byte) []byte {
				binary.BigEndian.PutUint32(data[0:4], 1234)
				return data
			},
			want: "file code",
		},
		{
			name: "truncated file",
			data: valid,
			mutate: func(data []byte) []byte {
				binary.BigEndian.PutUint32(data[24:28], uint32(len(data)/2+10))
				return data
			},
			want: "truncated",
		},
		{
			name: "unsupported header type",
			data: valid,
			mutate: func(data []byte) []byte {
				binary.LittleEndian.PutUint32(data[32:36], 3)
				return data
			},
			want: "shape type",
		},
		{
			name: "invalid record number",
			data: valid,
			mutate: func(data []byte) []byte {
				binary.BigEndian.PutUint32(data[100:104], 0)
				return data
			},
			want: "record header",
		},
		{
			name: "truncated record",
			data: valid,
			mutate: func(data []byte) []byte {
				trimmed := data[:len(data)-4]
				binary.BigEndian.PutUint32(trimmed[24:28], uint32(len(trimmed)/2))
				return trimmed
			},
			want: "truncated",
		},
		{
			name: "invalid part offset",
			data: buildTestShapefile(t, testRecord{
				shapeType: 5,
				parts:     [][]Point{testRing(0, 0, 1, 1), testRing(2, 2, 3, 3)},
			}),
			mutate: func(data []byte) []byte {
				binary.LittleEndian.PutUint32(data[156:160], 0)
				return data
			},
			want: "part offsets",
		},
		{
			name: "point outside WGS84",
			data: buildTestShapefile(t, testRecord{
				shapeType: 5,
				parts:     [][]Point{testRing(200, 0, 201, 1)},
			}),
			want: "WGS84",
		},
		{
			name: "unsupported record type",
			data: buildTestShapefile(t, testRecord{
				shapeType: 3,
				parts:     [][]Point{testRing(0, 0, 1, 1)},
			}),
			want: "unsupported shape type",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			data := tc.data
			if tc.mutate != nil {
				copied := append([]byte(nil), data...)
				data = tc.mutate(copied)
			}
			_, err := ParseShapefile(data)
			if err == nil {
				t.Fatal("ParseShapefile() error = nil, want an error")
			}
			if !strings.Contains(strings.ToLower(err.Error()), strings.ToLower(tc.want)) {
				t.Errorf("ParseShapefile() error = %q, want it to contain %q", err, tc.want)
			}
		})
	}
}

type testRecord struct {
	shapeType int32
	parts     [][]Point
}

// testRing returns a closed clockwise ring for the given bounds. Shapefile
// exterior rings are clockwise, so this matches real polygon records.
func testRing(minLon, minLat, maxLon, maxLat float64) Ring {
	return Ring{
		{Lon: minLon, Lat: minLat},
		{Lon: minLon, Lat: maxLat},
		{Lon: maxLon, Lat: maxLat},
		{Lon: maxLon, Lat: minLat},
		{Lon: minLon, Lat: minLat},
	}
}

// testHoleRing returns a closed counter-clockwise ring, the shapefile
// convention for interior rings.
func testHoleRing(minLon, minLat, maxLon, maxLat float64) Ring {
	ring := testRing(minLon, minLat, maxLon, maxLat)
	reversed := make(Ring, len(ring))
	for i := range ring {
		reversed[i] = ring[len(ring)-1-i]
	}
	return reversed
}

func buildTestShapefile(t *testing.T, records ...testRecord) []byte {
	t.Helper()

	var body []byte
	for i, record := range records {
		content := buildTestRecordContent(record)
		header := make([]byte, 8)
		binary.BigEndian.PutUint32(header[0:4], uint32(i+1))
		binary.BigEndian.PutUint32(header[4:8], uint32(len(content)/2))
		body = append(body, header...)
		body = append(body, content...)
	}

	file := make([]byte, 100+len(body))
	binary.BigEndian.PutUint32(file[0:4], 9994)
	binary.BigEndian.PutUint32(file[24:28], uint32(len(file)/2))
	binary.LittleEndian.PutUint32(file[28:32], 1000)
	binary.LittleEndian.PutUint32(file[32:36], 5)
	putTestBBox(file[36:68], testRecordsBounds(records))
	copy(file[100:], body)
	return file
}

func buildTestRecordContent(record testRecord) []byte {
	if record.shapeType == 0 {
		return make([]byte, 4)
	}

	var parts []int32
	var points []Point
	for _, part := range record.parts {
		parts = append(parts, int32(len(points)))
		points = append(points, part...)
	}

	content := make([]byte, 44+4*len(parts)+16*len(points))
	binary.LittleEndian.PutUint32(content[0:4], uint32(record.shapeType))
	putTestBBox(content[4:36], testPointsBounds(points))
	binary.LittleEndian.PutUint32(content[36:40], uint32(len(parts)))
	binary.LittleEndian.PutUint32(content[40:44], uint32(len(points)))

	for i, offset := range parts {
		binary.LittleEndian.PutUint32(content[44+4*i:48+4*i], uint32(offset))
	}
	offset := 44 + 4*len(parts)
	for i, point := range points {
		binary.LittleEndian.PutUint64(content[offset+16*i:offset+16*i+8], math.Float64bits(point.Lon))
		binary.LittleEndian.PutUint64(content[offset+16*i+8:offset+16*i+16], math.Float64bits(point.Lat))
	}
	return content
}

func testRecordsBounds(records []testRecord) BBox {
	var points []Point
	for _, record := range records {
		for _, part := range record.parts {
			points = append(points, part...)
		}
	}
	return testPointsBounds(points)
}

func testPointsBounds(points []Point) BBox {
	if len(points) == 0 {
		return BBox{}
	}
	bbox := BBox{
		MinLon: points[0].Lon,
		MinLat: points[0].Lat,
		MaxLon: points[0].Lon,
		MaxLat: points[0].Lat,
	}
	for _, point := range points[1:] {
		bbox.MinLon = math.Min(bbox.MinLon, point.Lon)
		bbox.MinLat = math.Min(bbox.MinLat, point.Lat)
		bbox.MaxLon = math.Max(bbox.MaxLon, point.Lon)
		bbox.MaxLat = math.Max(bbox.MaxLat, point.Lat)
	}
	return bbox
}

func putTestBBox(dst []byte, bbox BBox) {
	binary.LittleEndian.PutUint64(dst[0:8], math.Float64bits(bbox.MinLon))
	binary.LittleEndian.PutUint64(dst[8:16], math.Float64bits(bbox.MinLat))
	binary.LittleEndian.PutUint64(dst[16:24], math.Float64bits(bbox.MaxLon))
	binary.LittleEndian.PutUint64(dst[24:32], math.Float64bits(bbox.MaxLat))
}
