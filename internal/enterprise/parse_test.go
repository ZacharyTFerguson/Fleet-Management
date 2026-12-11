package enterprise

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"oilchange/internal/model"
	"oilchange/internal/oil"
)

func testdata(t *testing.T, elem ...string) string {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	root := filepath.Join(filepath.Dir(file), "..", "..", "testdata")
	return filepath.Join(append([]string{root}, elem...)...)
}

func TestParseDetailsByHeaderNotColumnLetter(t *testing.T) {
	f, err := os.Open(testdata(t, "enterprise", "details.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fills, stations, cards, err := ParseFills(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(fills) != 3 {
		t.Fatalf("fills %d", len(fills))
	}
	if fills[0].EFleetsID != "27TESTA" || fills[0].Odometer == nil || *fills[0].Odometer != 100000 {
		t.Fatalf("first fill %+v", fills[0])
	}
	if fills[2].UnusualY != true {
		t.Fatal("unusual Y")
	}
	if len(stations) == 0 {
		t.Fatal("gas stations")
	}
	if len(cards) == 0 {
		t.Fatal("cards")
	}
}

func TestParseShopROOilSeedAndNotOilPan(t *testing.T) {
	f, err := os.Open(testdata(t, "enterprise", "maintenance.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	ros, locs, oils, err := ParseShopROs(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(ros) != 3 {
		t.Fatalf("ros collapsed by RO ID, got %d", len(ros))
	}
	if len(locs) != 2 {
		t.Fatalf("locs %d", len(locs))
	}
	if len(oils) != 2 {
		t.Fatalf("oil changes %d (oil pan must not seed; dash completed date must still seed)", len(oils))
	}
	byCar := map[string]model.OilChange{}
	for _, o := range oils {
		byCar[o.EFleetsID] = o
	}
	if byCar["27TESTA"].Miles != 100500 {
		t.Fatalf("completed RO miles %+v", byCar["27TESTA"])
	}
	open := byCar["27TESTB"]
	if open.Miles != 179598 {
		t.Fatalf("under-review RO miles %+v", open)
	}
	if open.Date.IsZero() || open.Date.Format("2006-01-02") != "2026-08-30" {
		t.Fatalf("under-review RO should use created date, got %v", open.Date)
	}
	if !oil.IsOilChangeService("Full Synthetic Lube Oil Filter") {
		t.Fatal()
	}
}

func TestParseShopROsSkipsZeroOdometerOilSeed(t *testing.T) {
	csv := `RO Created Date,RO Completed Date,RO Status*,RO ID,Vehicle,Driver,VIN,License Num,Customer Vehicle ID,Maint Cost Code,Year,Make,Model,Odometer,RO Item ID,Service Desc,Qty,$/Unit,Parts,Labor,Subtotal,Savings,Total Price,Shop Name,Shop City,Shop State
06/10/2026,06/10/2026,Work Completed,92400001,27TESTA,VA Driver,VINTESTA,ABC123,VA19,VA19,2024,Subaru,Impreza,100500.0,1,Full Synthetic Lube Oil Filter,1.0,0.00,0.00,0.00,0.00,0.00,0.00,Valvoline Instant Oil Change,Town,Virginia
09/01/2026,09/01/2026,Work Completed,92400099,27TESTA,VA Driver,VINTESTA,ABC123,VA19,VA19,2024,Subaru,Impreza,0.0,1,Engine Oil & Filter Change,1.0,0.00,0.00,0.00,0.00,0.00,0.00,Firestone Complete Auto Care,Town,Virginia
`
	_, _, oils, err := ParseShopROs(strings.NewReader(csv))
	if err != nil {
		t.Fatal(err)
	}
	if len(oils) != 1 {
		t.Fatalf("zero-odo oil line must not seed last oil, got %d rows: %+v", len(oils), oils)
	}
	if oils[0].EFleetsID != "27TESTA" || oils[0].Miles != 100500 {
		t.Fatalf("want the real 100500 oil RO, got %+v", oils[0])
	}
}

func TestOpaquePDIID(t *testing.T) {
	f, err := os.Open(testdata(t, "enterprise", "fleetsummary.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	cars, err := ParseVehicles(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(cars) != 2 {
		t.Fatalf("cars %d", len(cars))
	}
	if !strings.HasPrefix(cars[0].PDIID, "PDI-") {
		t.Fatalf("pdi %s", cars[0].PDIID)
	}
	if strings.Contains(cars[0].PDIID, "VA") {
		t.Fatalf("region leaked into pdi %s", cars[0].PDIID)
	}
	if cars[0].Region != "VA" || cars[0].Nickname != "VA19" {
		t.Fatalf("nick/region %+v", cars[0])
	}
	if cars[0].EFleetsID != "27TESTA" {
		t.Fatalf("join key %s", cars[0].EFleetsID)
	}
}

func TestParseWrongCardSynthetic(t *testing.T) {
	f, err := os.Open(testdata(t, "enterprise", "details_wrongcard.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	fills, _, _, err := ParseFills(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(fills) != 6 {
		t.Fatalf("fills %d", len(fills))
	}
	var mixOn19 int
	for _, fl := range fills {
		if fl.CardID == "CARD-MIX-99" && fl.EFleetsID == "27VA19" {
			mixOn19++
		}
	}
	if mixOn19 != 1 {
		t.Fatalf("want one CARD-MIX-99 swipe on 27VA19, got %d", mixOn19)
	}
}

func TestHeaderTrimCustName(t *testing.T) {
	idx := headerIndex([]string{"Cust Name ", "Vehicle"})
	if _, ok := idx["cust name"]; !ok {
		t.Fatal("trimmed Cust Name")
	}
}

func TestMissingHeadersRefused(t *testing.T) {
	_, _, err := readCSV(strings.NewReader("Foo,Bar\n1,2\n"))
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, err = ParseFills(strings.NewReader("Foo,Bar\n1,2\n"))
	if err == nil {
		t.Fatal("should refuse")
	}
}
