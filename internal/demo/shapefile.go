package demo

import (
	"encoding/binary"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// This file implements just enough of the ESRI shapefile format to read the
// single Polygon layer in the EOS-RS flood proxy map. It deliberately avoids
// GDAL and third-party parsers: the command should work in the same small
// Alpine image as the API.

type Point struct {
	Lon float64
	Lat float64
}

type Ring []Point

type Polygon struct {
	Exterior Ring
	Holes    []Ring
}

type Shapefile struct {
	Polygons    []Polygon
	RecordCount int
	Bounds      BBox
}

func (p Polygon) Bounds() BBox {
	bbox, seen := BBox{}, false
	add := func(point Point) {
		if !seen {
			bbox = BBox{MinLon: point.Lon, MinLat: point.Lat, MaxLon: point.Lon, MaxLat: point.Lat}
			seen = true
			return
		}
		bbox.extend(point.Lon, point.Lat)
	}
	for _, point := range p.Exterior {
		add(point)
	}
	for _, hole := range p.Holes {
		for _, point := range hole {
			add(point)
		}
	}
	return bbox
}

// WKT renders the polygon with six decimal places (about 10 cm at the
// equator). The source data is much coarser than that, so this keeps the
// statement size down without changing the flood outline.
func (p Polygon) WKT() string {
	var builder strings.Builder
	builder.Grow((len(p.Exterior) + 1) * 24)
	builder.WriteString("POLYGON((")
	writeRing(&builder, p.Exterior)
	for _, hole := range p.Holes {
		builder.WriteString("),(")
		writeRing(&builder, hole)
	}
	builder.WriteString("))")
	return builder.String()
}

func writeRing(builder *strings.Builder, ring Ring) {
	for i, point := range ring {
		if i > 0 {
			builder.WriteByte(',')
		}
		builder.Write(strconv.AppendFloat(nil, point.Lon, 'f', 6, 64))
		builder.WriteByte(' ')
		builder.Write(strconv.AppendFloat(nil, point.Lat, 'f', 6, 64))
	}
}

func ParseShapefile(data []byte) (*Shapefile, error) {
	if len(data) < 100 {
		return nil, fmt.Errorf("shapefile is shorter than its 100 byte header")
	}
	if binary.BigEndian.Uint32(data[0:4]) != 9994 {
		return nil, fmt.Errorf("invalid shapefile file code")
	}
	declared := int64(int32(binary.BigEndian.Uint32(data[24:28]))) * 2
	if declared < 100 {
		return nil, fmt.Errorf("invalid shapefile length")
	}
	if declared > int64(len(data)) {
		return nil, fmt.Errorf("shapefile is truncated: header declares %d bytes, got %d", declared, len(data))
	}
	if binary.LittleEndian.Uint32(data[28:32]) != 1000 {
		return nil, fmt.Errorf("unsupported shapefile version")
	}
	if shapeType := int32(binary.LittleEndian.Uint32(data[32:36])); shapeType != 5 {
		return nil, fmt.Errorf("unsupported shapefile shape type %d (expected Polygon)", shapeType)
	}

	result := &Shapefile{}
	boundsSeen := false
	offset := int64(100)
	for offset < declared {
		if offset+8 > declared {
			return nil, fmt.Errorf("truncated record header at byte %d", offset)
		}
		recordNumber := int32(binary.BigEndian.Uint32(data[offset : offset+4]))
		contentWords := int64(int32(binary.BigEndian.Uint32(data[offset+4 : offset+8])))
		contentBytes := contentWords * 2
		if recordNumber <= 0 || contentBytes < 4 {
			return nil, fmt.Errorf("invalid record header at byte %d", offset)
		}
		if offset+8+contentBytes > declared {
			return nil, fmt.Errorf("record %d is truncated", recordNumber)
		}
		content := data[offset+8 : offset+8+contentBytes]
		offset += 8 + contentBytes
		result.RecordCount++

		shapeType := int32(binary.LittleEndian.Uint32(content[0:4]))
		switch shapeType {
		case 0:
			continue
		case 5:
			polygons, err := parsePolygonRecord(content)
			if err != nil {
				return nil, fmt.Errorf("record %d: %w", recordNumber, err)
			}
			for _, polygon := range polygons {
				bbox := polygon.Bounds()
				if boundsSeen {
					result.Bounds.extend(bbox.MinLon, bbox.MinLat)
					result.Bounds.extend(bbox.MaxLon, bbox.MaxLat)
				} else {
					result.Bounds = bbox
					boundsSeen = true
				}
				result.Polygons = append(result.Polygons, polygon)
			}
		default:
			return nil, fmt.Errorf("record %d: unsupported shape type %d", recordNumber, shapeType)
		}
	}
	return result, nil
}

func parsePolygonRecord(content []byte) ([]Polygon, error) {
	if len(content) < 44 {
		return nil, fmt.Errorf("polygon content is too short")
	}
	numParts := int(int32(binary.LittleEndian.Uint32(content[36:40])))
	numPoints := int(int32(binary.LittleEndian.Uint32(content[40:44])))
	if numParts < 1 || numPoints < 4 {
		return nil, fmt.Errorf("invalid part/point count %d/%d", numParts, numPoints)
	}
	if numParts > numPoints || numPoints > 1_000_000 {
		return nil, fmt.Errorf("implausible part/point count %d/%d", numParts, numPoints)
	}
	needed := 44 + 4*numParts + 16*numPoints
	if needed > len(content) {
		return nil, fmt.Errorf("polygon content is truncated")
	}

	parts := make([]int, numParts)
	for i := range parts {
		parts[i] = int(int32(binary.LittleEndian.Uint32(content[44+4*i : 48+4*i])))
	}
	if parts[0] != 0 {
		return nil, fmt.Errorf("first part does not start at point 0")
	}
	for i := 1; i < len(parts); i++ {
		if parts[i] <= parts[i-1] || parts[i] >= numPoints {
			return nil, fmt.Errorf("part offsets are invalid")
		}
	}

	pointOffset := 44 + 4*numParts
	points := make([]Point, numPoints)
	for i := range points {
		base := pointOffset + 16*i
		points[i] = Point{
			Lon: math.Float64frombits(binary.LittleEndian.Uint64(content[base : base+8])),
			Lat: math.Float64frombits(binary.LittleEndian.Uint64(content[base+8 : base+16])),
		}
		if points[i].Lon < -180 || points[i].Lon > 180 || points[i].Lat < -90 || points[i].Lat > 90 {
			return nil, fmt.Errorf("point %d is outside WGS84 bounds", i)
		}
	}

	rings := make([]Ring, 0, numParts)
	for i, start := range parts {
		end := numPoints
		if i+1 < len(parts) {
			end = parts[i+1]
		}
		if end-start < 4 {
			return nil, fmt.Errorf("ring %d has fewer than 4 points", i)
		}
		ring := append(Ring(nil), points[start:end]...)
		ring = removeConsecutiveDuplicates(ring)
		if len(ring) < 4 {
			return nil, fmt.Errorf("ring %d collapses to fewer than 4 points", i)
		}
		if ring[0] != ring[len(ring)-1] {
			ring = append(ring, ring[0])
		}
		if ringArea(ring) == 0 {
			continue
		}
		rings = append(rings, ring)
	}
	if len(rings) == 0 {
		return nil, fmt.Errorf("polygon has no usable rings")
	}

	// Shapefile exteriors are clockwise (negative signed area); holes are
	// counter-clockwise. The EOS-RS layer follows that convention. Fall back to
	// the largest ring if a producer got the orientation backwards.
	var exteriors []Ring
	var holes []Ring
	for _, ring := range rings {
		if ringArea(ring) < 0 {
			exteriors = append(exteriors, ring)
		} else {
			holes = append(holes, ring)
		}
	}
	if len(exteriors) == 0 {
		largest := 0
		for i := 1; i < len(holes); i++ {
			if math.Abs(ringArea(holes[i])) > math.Abs(ringArea(holes[largest])) {
				largest = i
			}
		}
		exteriors = append(exteriors, holes[largest])
		holes = append(holes[:largest], holes[largest+1:]...)
	}

	polygons := make([]Polygon, len(exteriors))
	for i, exterior := range exteriors {
		polygons[i].Exterior = exterior
	}
	for _, hole := range holes {
		target := -1
		smallestArea := math.Inf(1)
		for i, exterior := range exteriors {
			if !pointInRing(hole[0], exterior) {
				continue
			}
			area := math.Abs(ringArea(exterior))
			if area < smallestArea {
				smallestArea = area
				target = i
			}
		}
		if target >= 0 {
			polygons[target].Holes = append(polygons[target].Holes, hole)
		}
	}
	return polygons, nil
}

func removeConsecutiveDuplicates(ring Ring) Ring {
	if len(ring) == 0 {
		return ring
	}
	result := ring[:1]
	for _, point := range ring[1:] {
		if point != result[len(result)-1] {
			result = append(result, point)
		}
	}
	return result
}

func ringArea(ring Ring) float64 {
	var area float64
	for i := 0; i+1 < len(ring); i++ {
		area += ring[i].Lon*ring[i+1].Lat - ring[i+1].Lon*ring[i].Lat
	}
	return area / 2
}

func pointInRing(point Point, ring Ring) bool {
	inside := false
	for i, j := 0, len(ring)-1; i < len(ring); j, i = i, i+1 {
		pi, pj := ring[i], ring[j]
		if (pi.Lat > point.Lat) != (pj.Lat > point.Lat) &&
			point.Lon < (pj.Lon-pi.Lon)*(point.Lat-pi.Lat)/(pj.Lat-pi.Lat)+pi.Lon {
			inside = !inside
		}
	}
	return inside
}
