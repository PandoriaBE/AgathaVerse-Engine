package observability

import (
	"context"
	"testing"

	"micro_anime/internal/infrastructure/repository"
)

type memDailyStore struct {
	rows []repository.AnalyticsDailyRow
}

func (m *memDailyStore) UpsertAnalyticsDaily(ctx context.Context, rows []repository.AnalyticsDailyRow) error {
	m.rows = append(m.rows, rows...)
	return nil
}

func (m *memDailyStore) PruneAnalyticsDaily(ctx context.Context, retentionDays int) error {
	return nil
}

func (m *memDailyStore) QueryAnalyticsOverview(ctx context.Context, days int) (repository.AnalyticsOverview, error) {
	return repository.AnalyticsOverview{Days: days}, nil
}

func (m *memDailyStore) QueryAnalyticsContent(ctx context.Context, days, limit int) (repository.AnalyticsContent, error) {
	return repository.AnalyticsContent{Days: days}, nil
}

func TestDailyAnalytics_BufferAndFlush(t *testing.T) {
	store := &memDailyStore{}
	da := NewDailyAnalytics(store, nil)

	da.RecordTraffic("apk", "ID", "Dart/3.5 (dart:io)")
	da.RecordTraffic("bot", "US", "Googlebot/2.1") // ignored
	da.RecordProvider("moviegat_playback", "DNF", 420)
	da.RecordProvider("moviegat_playback", "DNF", 180)
	da.RecordDNF("moviegat", "1541802", "apk")
	da.RecordSearch("moviegat", "  Operasi   Pesta Copet ", 0)
	da.RecordContentView("moviegat", "1541802", "apk")
	da.RecordContentPlay("moviegat", "496243", "1080p")

	if err := da.Flush(context.Background()); err != nil {
		t.Fatalf("flush failed: %v", err)
	}
	if len(store.rows) == 0 {
		t.Fatal("expected flushed rows")
	}

	foundProvider := false
	foundSearch := false
	foundDNF := false
	for _, r := range store.rows {
		if r.Metric == "provider_req" && r.Dim1 == "moviegat_playback" && r.Dim2 == "DNF" {
			foundProvider = true
			if r.Count != 2 || r.SumMs != 600 {
				t.Fatalf("unexpected provider agg: %+v", r)
			}
		}
		if r.Metric == "search" && r.Dim1 == "moviegat" && r.Dim2 == "operasi pesta copet" && r.Dim3 == "zero" {
			foundSearch = true
		}
		if r.Metric == "dnf" && r.Dim1 == "moviegat" && r.Dim2 == "1541802" && r.Dim3 == "apk" {
			foundDNF = true
		}
	}
	if !foundProvider || !foundSearch || !foundDNF {
		t.Fatalf("missing expected metrics: provider=%v search=%v dnf=%v rows=%+v", foundProvider, foundSearch, foundDNF, store.rows)
	}
}

func TestDetectOSAndClient(t *testing.T) {
	osName, client := DetectOSAndClient("Dart/3.5 (dart:io)")
	if osName != "android" || client != "flutter" {
		t.Fatalf("expected android/flutter, got %s/%s", osName, client)
	}
	osName, client = DetectOSAndClient("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 Chrome/137.0.0.0 Safari/537.36")
	if osName != "windows" || client != "chrome" {
		t.Fatalf("expected windows/chrome, got %s/%s", osName, client)
	}
}
