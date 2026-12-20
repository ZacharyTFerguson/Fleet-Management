package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"oilchange/internal/model"
	"oilchange/internal/store"
)

func TestValidateNeonBackupURL(t *testing.T) {
	if err := validateNeonBackupURL(""); err == nil {
		t.Fatal("empty")
	}
	if err := validateNeonBackupURL("postgres://u:p@db.chjqcznyxvtjbamttqdj.supabase.co/postgres"); err == nil {
		t.Fatal("xray")
	}
	if err := validateNeonBackupURL("postgres://u:p@db.hdtwfdjdvdzdxfdriyzn.supabase.co/postgres"); err == nil {
		t.Fatal("supabase")
	}
	if err := validateNeonBackupURL("postgres://u:p@ep-raspy-moon-a52206a2-pooler.us-east-2.aws.neon.tech/db"); err == nil {
		t.Fatal("pooler")
	}
	if err := validateNeonBackupURL("postgres://u:p@localhost:5432/db"); err == nil {
		t.Fatal("not neon")
	}
	if err := validateNeonBackupURL("postgres://u:p@ep-raspy-moon-a52206a2.us-east-2.aws.neon.tech/Fleet_Manage_Oil?sslmode=require"); err != nil {
		t.Fatal(err)
	}
}

func TestCopyDurableSQLiteToSQLite(t *testing.T) {
	ctx := context.Background()
	src, err := store.Open("sqlite", filepath.Join(t.TempDir(), "src.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	dest, err := store.Open("sqlite", filepath.Join(t.TempDir(), "dest.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer dest.Close()

	odo := 100000
	at := time.Date(2026, 8, 1, 15, 4, 5, 0, time.UTC)
	if err := src.UpsertCar(ctx, model.Car{PDIID: "PDI-0042", EFleetsID: "27TESTA", Nickname: "VA19", IntervalMiles: 5000}); err != nil {
		t.Fatal(err)
	}
	if err := src.UpsertFill(ctx, model.Fill{EFleetsID: "27TESTA", Odometer: &odo, ProviderTransactionTime: at, Source: model.SourceFuelDetails, MerchantName: "Shell"}); err != nil {
		t.Fatal(err)
	}
	if err := src.UpsertStation(ctx, model.GasStation{ID: "st1", Name: "Shell", Address: "1 Main"}); err != nil {
		t.Fatal(err)
	}
	if err := src.UpsertMaintLoc(ctx, model.MaintenanceLocation{ID: "ml1", Name: "PDI Shop"}); err != nil {
		t.Fatal(err)
	}
	if err := src.UpsertShopRO(ctx, model.ShopRO{ROID: "RO1", EFleetsID: "27TESTA", Odometer: 100500, At: at.Add(24 * time.Hour), LocationName: "PDI Shop", ServiceDesc: "oil/lube"}); err != nil {
		t.Fatal(err)
	}
	if err := src.InsertOilChange(ctx, model.OilChange{EFleetsID: "27TESTA", Miles: 100500, Date: at, Location: "PDI Shop", Source: "shop_ro"}); err != nil {
		t.Fatal(err)
	}
	if err := src.WriteLastReading(ctx, "27TESTA", 100010, at, model.SourceFuelDetails); err != nil {
		t.Fatal(err)
	}
	if err := src.SetHold(ctx, "27TESTA", model.HoldUnusualY, "copied as-is"); err != nil {
		t.Fatal(err)
	}
	link := "27TESTA"
	if err := src.UpsertDevice(ctx, model.OneStepDevice{FactoryID: "FACT1", DeviceID: "dev1", DisplayName: "label-only", LinkedCarEFleetsID: &link, Active: true}); err != nil {
		t.Fatal(err)
	}
	if err := src.SaveMilesSince(ctx, model.DriveStopMiles{FactoryID: "FACT1", Since: at, Miles: 12.5}); err != nil {
		t.Fatal(err)
	}
	if err := src.UpsertCard(ctx, model.Card{ID: "CARD1", CompanyVehicleNumber: "CVN1", LinkedCarEFleetsID: &link}); err != nil {
		t.Fatal(err)
	}
	if err := src.UpsertCardTx(ctx, model.CardTx{CardID: "CARD1", At: at, StationName: "Shell", RecordedEFleetsID: "27TESTA", Odometer: &odo}); err != nil {
		t.Fatal(err)
	}
	if err := src.ReplacePairings(ctx, []model.CardPairing{{CardID: "CARD1", EntityType: "car", EntityKey: "27TESTA", EvidenceN: 1, Score: 1, Best: true}}); err != nil {
		t.Fatal(err)
	}
	if err := src.ReplaceEras(ctx, []model.CardEra{{
		CardID: "CARD1", EFleetsID: "27TESTA", HolderType: "car", HolderKey: "27TESTA",
		From: at, To: at, EvidenceN: 1, Stations: []string{"Shell"}, Rung: 3,
	}}); err != nil {
		t.Fatal(err)
	}

	counts, err := CopyDurable(ctx, src, dest)
	if err != nil {
		t.Fatal(err)
	}
	if counts.Cars != 1 || counts.Fills != 1 || counts.Holds != 1 || counts.Devices != 1 || counts.Miles != 1 || counts.Eras != 1 {
		t.Fatalf("counts %+v", counts)
	}
	if !strings.Contains(counts.LogLine(), "eras=1") || strings.Contains(counts.LogLine(), "postgres://") {
		t.Fatalf("log %q", counts.LogLine())
	}

	got, err := dest.CarByEFleets(ctx, "27TESTA")
	if err != nil {
		t.Fatal(err)
	}
	if got.PDIID != "PDI-0042" {
		t.Fatalf("pdi %s", got.PDIID)
	}
	if got.LastReadingMiles == nil || *got.LastReadingMiles != 100010 {
		t.Fatalf("last reading %+v", got.LastReadingMiles)
	}
	if got.HoldReason == nil || *got.HoldReason != model.HoldUnusualY {
		t.Fatalf("hold must be copied, not cleared: %+v", got.HoldReason)
	}
	if got.LastOilMiles == nil || *got.LastOilMiles != 100500 {
		t.Fatalf("last oil %+v", got.LastOilMiles)
	}

	fills, err := dest.ListFills(ctx, "27TESTA")
	if err != nil || len(fills) != 1 {
		t.Fatalf("fills %d %v", len(fills), err)
	}
	holds, err := dest.ListHoldEvents(ctx)
	if err != nil || len(holds) != 1 || !holds[0].Open {
		t.Fatalf("holds %+v %v", holds, err)
	}
	devs, err := dest.ListDevices(ctx)
	if err != nil || len(devs) != 1 || devs[0].FactoryID != "FACT1" {
		t.Fatalf("devices %+v %v", devs, err)
	}
	eras, err := dest.ListEras(ctx)
	if err != nil || len(eras) != 1 || eras[0].CardID != "CARD1" || eras[0].Rung != 3 {
		t.Fatalf("eras %+v %v", eras, err)
	}

	again, err := CopyDurable(ctx, src, dest)
	if err != nil {
		t.Fatal(err)
	}
	if again.Cars != 1 {
		t.Fatalf("second copy %+v", again)
	}
	holds, err = dest.ListHoldEvents(ctx)
	if err != nil || len(holds) != 1 {
		t.Fatalf("hold events duplicated: %d %v", len(holds), err)
	}
	oils, err := dest.ListOilChanges(ctx)
	if err != nil || len(oils) != 1 {
		t.Fatalf("oil changes duplicated: %d %v", len(oils), err)
	}
}

// sqlite flips hold_events.open in place (WriteLastReading / SetHold / ClearHolds).
// CopyDurable used to treat (efleets_id, reason, at, open) as an append-only key, so a
// later backup inserted a closed twin and left dest's original open=true row forever.
// Restore / oilchange holds / sync holds[] then disagree with cars.hold_reason.
func TestCopyDurableClosesHoldWhenSourceClears(t *testing.T) {
	ctx := context.Background()
	src, dest := openCopyPair(t)
	defer src.Close()
	defer dest.Close()

	if err := src.UpsertCar(ctx, model.Car{EFleetsID: "27TESTA", Nickname: "VA19", IntervalMiles: 5000}); err != nil {
		t.Fatal(err)
	}
	if err := src.SetHold(ctx, "27TESTA", model.HoldNoDevice, "no live factory_id"); err != nil {
		t.Fatal(err)
	}
	if _, err := CopyDurable(ctx, src, dest); err != nil {
		t.Fatal(err)
	}
	open, err := dest.OpenHolds(ctx)
	if err != nil || len(open) != 1 {
		t.Fatalf("first backup open holds=%d err=%v", len(open), err)
	}

	at := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	if err := src.WriteLastReading(ctx, "27TESTA", 100010, at, model.SourceFuelDetails); err != nil {
		t.Fatal(err)
	}
	if _, err := CopyDurable(ctx, src, dest); err != nil {
		t.Fatal(err)
	}

	got, err := dest.CarByEFleets(ctx, "27TESTA")
	if err != nil {
		t.Fatal(err)
	}
	if got.HoldReason != nil {
		t.Fatalf("cars.hold_reason should clear on dest, got %q", *got.HoldReason)
	}
	open, err = dest.OpenHolds(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 0 {
		t.Fatalf("dest still has phantom open HOLD after source cleared: %+v", open)
	}
	all, err := dest.ListHoldEvents(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range all {
		if h.Open {
			t.Fatalf("dest hold_events still open: %+v", all)
		}
	}
}

// SetHold closes the prior reason on sqlite. Dest must not keep the old open row.
func TestCopyDurableSupersedeHoldClosesPriorReason(t *testing.T) {
	ctx := context.Background()
	src, dest := openCopyPair(t)
	defer src.Close()
	defer dest.Close()

	if err := src.UpsertCar(ctx, model.Car{EFleetsID: "27TESTA", Nickname: "VA19"}); err != nil {
		t.Fatal(err)
	}
	if err := src.SetHold(ctx, "27TESTA", model.HoldNoDriveStop, "no drive-stop miles"); err != nil {
		t.Fatal(err)
	}
	if _, err := CopyDurable(ctx, src, dest); err != nil {
		t.Fatal(err)
	}
	if err := src.SetHold(ctx, "27TESTA", model.HoldNoDevice, "no live factory_id"); err != nil {
		t.Fatal(err)
	}
	if _, err := CopyDurable(ctx, src, dest); err != nil {
		t.Fatal(err)
	}

	got, err := dest.CarByEFleets(ctx, "27TESTA")
	if err != nil {
		t.Fatal(err)
	}
	if got.HoldReason == nil || *got.HoldReason != model.HoldNoDevice {
		t.Fatalf("hold_reason %+v", got.HoldReason)
	}
	open, err := dest.OpenHolds(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(open) != 1 || open[0].Reason != model.HoldNoDevice {
		t.Fatalf("want only current HOLD open on dest, got %+v", open)
	}
}

func openCopyPair(t *testing.T) (*store.Store, *store.Store) {
	t.Helper()
	src, err := store.Open("sqlite", filepath.Join(t.TempDir(), "src.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	dest, err := store.Open("sqlite", filepath.Join(t.TempDir(), "dest.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	return src, dest
}

func TestBackupNeonIntegration(t *testing.T) {
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		t.Skip("DATABASE_URL not set")
	}
	if err := validateNeonBackupURL(url); err != nil {
		t.Skip(err.Error())
	}
	dest, err := store.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	defer dest.Close()
	if _, err := dest.ListCars(context.Background()); err != nil {
		t.Fatal(err)
	}
}
