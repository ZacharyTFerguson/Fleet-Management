package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"oilchange/internal/config"
	"oilchange/internal/store"
)

// TestSyncEnterpriseFullDumpIngest documents the operator path:
//   oilchange sync-enterprise --vehicles fleetsummary.csv --fuel-details details.csv --shop-ro maintenance.csv
// Maintenance may arrive before Fleet Summary; a later roster import must reconcile last oil.
func TestSyncEnterpriseFullDumpIngest(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "enterprise-full.sqlite")
	st, err := store.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := &App{Cfg: config.Config{SQLitePath: dbPath}, Store: st}

	// Maintenance-first drop (common operator habit).
	if err := a.SyncEnterprise(ctx, "", "", testdata("enterprise", "maintenance.csv"), ""); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CarByEFleets(ctx, "27TESTA"); err == nil {
		t.Fatal("maintenance-only ingest must not create roster cars")
	}

	if err := a.SyncEnterprise(ctx,
		testdata("enterprise", "fleetsummary.csv"),
		testdata("enterprise", "details.csv"),
		"",
		"",
	); err != nil {
		t.Fatal(err)
	}

	cars, err := st.ListCars(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(cars) != 2 {
		t.Fatalf("roster cars %d want 2 demo units", len(cars))
	}
	car, err := st.CarByEFleets(ctx, "27TESTA")
	if err != nil {
		t.Fatal(err)
	}
	if car.LastOilMiles == nil || *car.LastOilMiles != 100500 {
		t.Fatalf("maintenance-first must reconcile last oil on roster import: %+v", car.LastOilMiles)
	}
	if car.LastReadingMiles != nil {
		t.Fatalf("sync-enterprise must not invent Last Reading: %+v", car.LastReadingMiles)
	}

	fills, err := st.ListFills(ctx, "27TESTA")
	if err != nil {
		t.Fatal(err)
	}
	if len(fills) != 2 {
		t.Fatalf("DETAILS fills for 27TESTA %d want 2", len(fills))
	}

	txs, err := st.ListCardTxs(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(txs) != 3 {
		t.Fatalf("card_transactions %d want 3 (2 for TESTA + 1 TESTB)", len(txs))
	}
	newest := txs[0]
	if newest.RecordedEFleetsID != "27TESTA" || newest.At.Day() != 2 {
		t.Fatalf("ListCardTxs must be newest-first: %+v", txs)
	}
}

// TestLiveSep6IngestLandsInSQLite walks the operator dump path with fixtures
// derived from the real Sep 2026 export headers: Fleet Summary + Fuel DETAILS
// + Maintenance Detail -> sqlite. A full 90d/12mo dump uses the same flags:
//
//	oilchange sync-enterprise --vehicles fleetsummary.csv \
//	    --fuel-details details.csv --shop-ro maintenance.csv
//
// Overlapping dumps are the norm (a 90d pull repeats most of last month's
// punches), so the second half of this test locks re-ingest idempotency —
// including punches with a blank Provider Odometer (EV charging), which the
// UNIQUE(efleets_id, provider_transaction_time, odometer) key alone cannot
// dedupe because NULLs never conflict.
func TestLiveSep6IngestLandsInSQLite(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "live-sep6.sqlite")
	st, err := store.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := &App{Cfg: config.Config{SQLitePath: dbPath}, Store: st}

	sync := func() {
		t.Helper()
		if err := a.SyncEnterprise(ctx,
			testdata("enterprise", "live_sep6", "fleetsummary.csv"),
			testdata("enterprise", "live_sep6", "details.csv"),
			testdata("enterprise", "live_sep6", "maintenance.csv"),
			"",
		); err != nil {
			t.Fatal(err)
		}
	}
	sync()

	cars, err := st.ListCars(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(cars) != 3 {
		t.Fatalf("roster cars=%d want 3 (27ZZZZ is not on Fleet Summary): %+v", len(cars), cars)
	}
	for _, c := range cars {
		if c.LastReadingMiles != nil {
			t.Fatalf("Enterprise ingest must never invent Last Reading: %s %+v", c.EFleetsID, c.LastReadingMiles)
		}
	}

	assertFills := func() {
		t.Helper()
		fillsA, err := st.ListFills(ctx, "27SEPA")
		if err != nil {
			t.Fatal(err)
		}
		if len(fillsA) != 2 {
			t.Fatalf("27SEPA fills=%d want 2", len(fillsA))
		}
		fillsB, err := st.ListFills(ctx, "27SEPB")
		if err != nil {
			t.Fatal(err)
		}
		if len(fillsB) != 3 {
			t.Fatalf("27SEPB fills=%d want 3 (one EV punch with no odometer)", len(fillsB))
		}
		noOdo := 0
		for _, f := range fillsB {
			if f.Odometer == nil {
				noOdo++
			}
		}
		if noOdo != 1 {
			t.Fatalf("27SEPB punches without odometer=%d want exactly 1", noOdo)
		}
		fillsZ, err := st.ListFills(ctx, "27ZZZZ")
		if err != nil {
			t.Fatal(err)
		}
		if len(fillsZ) != 0 {
			t.Fatalf("off-roster 27ZZZZ punches must be skipped, got %d", len(fillsZ))
		}
		txs, err := st.ListCardTxs(ctx, "")
		if err != nil {
			t.Fatal(err)
		}
		if len(txs) != 5 {
			t.Fatalf("card_transactions=%d want 5 (roster punches only)", len(txs))
		}
	}
	assertFills()

	rosA, err := st.ListShopROs(ctx, "27SEPA")
	if err != nil {
		t.Fatal(err)
	}
	if len(rosA) != 1 {
		t.Fatalf("27SEPA shop ROs=%d want 1 (line items collapse to one RO)", len(rosA))
	}
	carA, err := st.CarByEFleets(ctx, "27SEPA")
	if err != nil {
		t.Fatal(err)
	}
	if carA.LastOilMiles == nil || *carA.LastOilMiles != 119800 {
		t.Fatalf("27SEPA last oil must seed from the lube RO: %+v", carA.LastOilMiles)
	}
	carB, err := st.CarByEFleets(ctx, "27SEPB")
	if err != nil {
		t.Fatal(err)
	}
	if carB.LastOilMiles != nil {
		t.Fatalf("brake RO must not seed last oil: %+v", *carB.LastOilMiles)
	}
	carC, err := st.CarByEFleets(ctx, "26SEPC")
	if err != nil {
		t.Fatal(err)
	}
	if carC.LastOilMiles == nil || *carC.LastOilMiles != 65000 {
		t.Fatalf("26SEPC last oil must seed from the oil & filter RO: %+v", carC.LastOilMiles)
	}

	// Overlapping dumps: same files twice more must not add a single row.
	sync()
	sync()
	assertFills()

	rosA, err = st.ListShopROs(ctx, "27SEPA")
	if err != nil {
		t.Fatal(err)
	}
	if len(rosA) != 1 {
		t.Fatalf("re-ingest duplicated shop ROs: %d", len(rosA))
	}
	carA, err = st.CarByEFleets(ctx, "27SEPA")
	if err != nil {
		t.Fatal(err)
	}
	if carA.LastOilMiles == nil || *carA.LastOilMiles != 119800 {
		t.Fatalf("re-ingest moved last oil: %+v", carA.LastOilMiles)
	}
}

func TestSyncEnterpriseZeroOdoOilRODoesNotWipeLastOil(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "zero-odo-oil.sqlite")
	st, err := store.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	a := &App{Cfg: config.Config{SQLitePath: dbPath}, Store: st}

	if err := a.SyncEnterprise(ctx,
		testdata("enterprise", "fleetsummary.csv"),
		"",
		testdata("enterprise", "maintenance.csv"),
		"",
	); err != nil {
		t.Fatal(err)
	}
	car, err := st.CarByEFleets(ctx, "27TESTA")
	if err != nil {
		t.Fatal(err)
	}
	if car.LastOilMiles == nil || *car.LastOilMiles != 100500 {
		t.Fatalf("setup last oil %+v", car.LastOilMiles)
	}

	shop := filepath.Join(t.TempDir(), "zero-odo-oil.csv")
	csv := `RO Created Date,RO Completed Date,RO Status*,RO ID,Vehicle,Driver,VIN,License Num,Customer Vehicle ID,Maint Cost Code,Year,Make,Model,Odometer,RO Item ID,Service Desc,Qty,$/Unit,Parts,Labor,Subtotal,Savings,Total Price,Shop Name,Shop City,Shop State
09/01/2026,09/01/2026,Work Completed,92400999,27TESTA,VA Driver,VINTESTA,ABC123,VA19,VA19,2024,Subaru,Impreza,0.0,1,Engine Oil & Filter Change,1.0,0.00,0.00,0.00,0.00,0.00,0.00,Firestone Complete Auto Care,Town,Virginia
`
	if err := os.WriteFile(shop, []byte(csv), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := a.SyncEnterprise(ctx, "", "", shop, ""); err != nil {
		t.Fatal(err)
	}
	car, err = st.CarByEFleets(ctx, "27TESTA")
	if err != nil {
		t.Fatal(err)
	}
	if car.LastOilMiles == nil || *car.LastOilMiles != 100500 {
		t.Fatalf("later 0.0-odo oil RO wiped last oil: %+v", car.LastOilMiles)
	}
}
