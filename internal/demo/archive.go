package demo

import (
	"archive/zip"
	"bytes"
	"fmt"
	"io"
	"strings"
)

const maxNestedZipBytes int64 = 50 * 1024 * 1024
const maxShapefileBytes int64 = 50 * 1024 * 1024

// ReadFloodPolygonsFromZip opens the HDX archive in memory and reads the nested
// shapefile zip. Nothing is extracted to disk, so archive entry names never
// become filesystem paths and cannot escape the cache directory.
func ReadFloodPolygonsFromZip(path string) (*Shapefile, string, error) {
	outer, err := zip.OpenReader(path)
	if err != nil {
		return nil, "", fmt.Errorf("open source archive: %w", err)
	}
	defer outer.Close()

	var nested *zip.File
	for _, file := range outer.File {
		if file.FileInfo().IsDir() {
			continue
		}
		if strings.HasSuffix(strings.ToLower(file.Name), "_shp.zip") {
			if nested != nil {
				return nil, "", fmt.Errorf("source archive contains more than one nested shapefile zip")
			}
			nested = file
		}
	}
	if nested == nil {
		return nil, "", fmt.Errorf("source archive does not contain a nested *_SHP.zip")
	}
	if nested.UncompressedSize64 > uint64(maxNestedZipBytes) {
		return nil, "", fmt.Errorf("nested shapefile zip is larger than %d bytes", maxNestedZipBytes)
	}
	nestedData, err := readZipFile(nested, maxNestedZipBytes)
	if err != nil {
		return nil, "", fmt.Errorf("read nested shapefile zip: %w", err)
	}

	inner, err := zip.NewReader(bytes.NewReader(nestedData), int64(len(nestedData)))
	if err != nil {
		return nil, "", fmt.Errorf("open nested shapefile zip: %w", err)
	}
	var shapefile *zip.File
	for _, file := range inner.File {
		if file.FileInfo().IsDir() {
			continue
		}
		if strings.HasSuffix(strings.ToLower(file.Name), ".shp") {
			if shapefile != nil {
				return nil, "", fmt.Errorf("nested zip contains more than one .shp file")
			}
			shapefile = file
		}
	}
	if shapefile == nil {
		return nil, "", fmt.Errorf("nested zip does not contain a .shp file")
	}
	if shapefile.UncompressedSize64 > uint64(maxShapefileBytes) {
		return nil, "", fmt.Errorf(".shp is larger than %d bytes", maxShapefileBytes)
	}
	shapefileData, err := readZipFile(shapefile, maxShapefileBytes)
	if err != nil {
		return nil, "", fmt.Errorf("read .shp: %w", err)
	}
	parsed, err := ParseShapefile(shapefileData)
	if err != nil {
		return nil, "", fmt.Errorf("parse .shp: %w", err)
	}
	return parsed, shapefile.Name, nil
}

func readZipFile(file *zip.File, limit int64) ([]byte, error) {
	reader, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer reader.Close()

	var buffer bytes.Buffer
	if file.UncompressedSize64 > 0 {
		buffer.Grow(int(file.UncompressedSize64))
	}
	written, err := io.Copy(&buffer, io.LimitReader(reader, limit+1))
	if err != nil {
		return nil, err
	}
	if written > limit {
		return nil, fmt.Errorf("entry exceeds %d bytes", limit)
	}
	return buffer.Bytes(), nil
}
