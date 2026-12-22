package calendar

import (
	"archive/zip"
	"bytes"
	_ "embed"
	"fmt"
	"io"
	"sync"
	"time"
)

// TZDataVersion identifies the timezone rules used by every schedule.
const TZDataVersion = "2026c"

// zoneinfo.zip contains the IANA timezone files from the Go 1.27.3
// distribution's lib/time/zoneinfo.zip, repacked with deflate compression.
// Update TZDataVersion and the preview fixture when updating this archive.
//
//go:embed zoneinfo.zip
var zoneinfo []byte

var openZoneinfo = sync.OnceValues(func() (*zip.Reader, error) {
	return zip.NewReader(bytes.NewReader(zoneinfo), int64(len(zoneinfo)))
})

func loadLocation(name string) (*time.Location, error) {
	if name == "UTC" {
		return time.UTC, nil
	}
	archive, err := openZoneinfo()
	if err != nil {
		return nil, fmt.Errorf("open embedded tzdata: %w", err)
	}
	file, err := archive.Open(name)
	if err != nil {
		return nil, fmt.Errorf("unsupported IANA timezone %q", name)
	}
	defer file.Close()
	data, err := io.ReadAll(file)
	if err != nil {
		return nil, fmt.Errorf("read embedded timezone %q: %w", name, err)
	}
	return time.LoadLocationFromTZData(name, data)
}
