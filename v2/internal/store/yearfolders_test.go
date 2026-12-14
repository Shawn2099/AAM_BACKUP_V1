package store_test

import (
	"context"
	"testing"
)

// P117: the destination name of a year is fixed at the first backup per destination; a later write keeps it.
// P78: a remembered name on any destination means the year was backed up.
func TestYearDestName(t *testing.T) {
	ctx := context.Background()
	db := openCreatedDB(t, t.TempDir())
	if name, copied, err := db.YearDestName(ctx, "nas", "FY26-27"); err != nil || name != "" || copied {
		t.Fatalf("fresh = %q %v %v", name, copied, err)
	}
	if any, err := db.YearBackedUpAnywhere(ctx, "FY26-27"); err != nil || any {
		t.Fatalf("fresh anywhere = %v %v", any, err)
	}
	for _, n := range []string{"FY 26-27", "fy26-27"} {
		if err := db.RememberYearDestName(ctx, "nas", "FY26-27", n); err != nil {
			t.Fatal(err)
		}
	}
	if name, _, err := db.YearDestName(ctx, "nas", "FY26-27"); err != nil || name != "FY 26-27" {
		t.Fatalf("nas = %q %v, want the first name", name, err)
	}
	if name, _, _ := db.YearDestName(ctx, "cloud", "FY26-27"); name != "" {
		t.Fatalf("cloud = %q, want none (per destination)", name)
	}
	if any, err := db.YearBackedUpAnywhere(ctx, "FY26-27"); err != nil || !any {
		t.Fatalf("anywhere = %v %v", any, err)
	}
	if any, _ := db.YearBackedUpAnywhere(ctx, "FY27-28"); any {
		t.Fatal("another year counted")
	}
}
