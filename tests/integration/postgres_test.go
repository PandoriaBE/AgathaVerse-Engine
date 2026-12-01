//go:build integration

package integration

import (
	"context"
	"github.com/google/uuid"
	"micro_anime/internal/domain"
	"micro_anime/internal/infrastructure/database"
	"micro_anime/internal/infrastructure/repository"
	"os"
	"testing"
)

// Run against a migrated, isolated test database, never production.
func TestPostgresHistoryOwnershipAndTransaction(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("NOT VERIFIED: TEST_DATABASE_URL belum diisi")
	}
	db, err := database.Open(dsn)
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, _ := db.DB()
	defer sqlDB.Close()
	user, other := uuid.NewString(), uuid.NewString()
	if err = db.Exec("INSERT INTO users(id,display_name) VALUES (?,?),(?,?)", user, "test", other, "other").Error; err != nil {
		t.Fatal(err)
	}
	defer db.Exec("DELETE FROM users WHERE id IN (?,?)", user, other)
	r := repository.New(db)
	ctx := context.Background()
	h := domain.History{AnimeID: "20", Episode: 1, PositionSeconds: 10, DurationSeconds: 60}
	if err = r.Save(ctx, user, h, false); err != nil {
		t.Fatal(err)
	}
	h.PositionSeconds = 30
	if err = r.Save(ctx, user, h, false); err != nil {
		t.Fatal(err)
	}
	result, err := r.List(ctx, user, "", 1, 20, false)
	if err != nil || len(result.Items) != 1 || result.Items[0].PositionSeconds != 30 {
		t.Fatal(result, err)
	}
	progressResult, err := r.List(ctx, user, "20", 1, 20, false)
	if err != nil || len(progressResult.Items) != 1 || progressResult.Items[0].Episode != 1 {
		t.Fatal("per anime progress query failed", progressResult, err)
	}
	result, err = r.List(ctx, other, "", 1, 20, false)
	if err != nil || len(result.Items) != 0 {
		t.Fatal("ownership", result, err)
	}
	if err = r.Delete(ctx, other, "20"); err != nil {
		t.Fatal(err)
	}
	result, err = r.List(ctx, user, "", 1, 20, false)
	if err != nil || len(result.Items) != 1 {
		t.Fatal("cross-user delete", err)
	}
	if err = r.Delete(ctx, user, "20"); err != nil {
		t.Fatal(err)
	}
	var count int64
	db.Table("anime_watch_progress").Where("user_id = ?", user).Count(&count)
	if count != 0 {
		t.Fatal("progress not deleted")
	}
}
