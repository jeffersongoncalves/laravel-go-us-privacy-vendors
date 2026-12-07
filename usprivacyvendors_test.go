package usprivacyvendors_test

import (
	"slices"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/laraveltest"
	"go.laravel.com/model"

	vendors "github.com/jeffersongoncalves/laravel-go-us-privacy-vendors"
)

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestProcessorsNeedTheStatutoryTermsThirdPartiesNone(t *testing.T) {
	defaults := vendors.DefaultConfig()
	if len(defaults.ProcessorChecklist) != 10 || defaults.ProcessorChecklist[0].Key != "instructions" ||
		len(defaults.ThirdPartyChecklist) != 0 {
		t.Error("checklists")
	}
	if !vendors.Processor.RequiresContract() || vendors.ThirdParty.RequiresContract() {
		t.Error("contracts")
	}
}

func TestIssuesFollowTheVendorLifecycle(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{
		Drivers: []db.Driver{sqlite.Driver},
		Packages: []laravel.Package{vendors.New(func(cfg *vendors.Config) {
			cfg.ProcessorChecklist = []vendors.ChecklistItem{{"instructions", "Instructions"}, {"duration", "Duration"}}
		})},
	}, laraveltest.Env(map[string]string{"DATABASE_URL": "sqlite::memory:"}), laraveltest.RefreshDatabase)
	ctx := client.Context()
	v := vendors.From(ctx)
	issues := func(vendor vendors.Vendor, want ...vendors.Issue) {
		t.Helper()
		if got := v.Issues(ctx, vendor); !slices.Equal(got, want) {
			t.Errorf("%s issues = %v, want %v", vendor.Name, got, want)
		}
	}

	signed := must(date.Parse("2026-01-10"))
	checklist := db.NewJSON(map[string]bool{"instructions": true})
	purpose := "Deliver orders"
	shipping := vendors.Vendor{Name: "ShipFast", Role: vendors.Processor, Risk: vendors.High, BusinessPurpose: &purpose,
		DpaSignedAt: &signed, DpaChecklist: &checklist}
	ok(t, model.Create(ctx, &shipping))
	if got := v.MissingChecklistItems(shipping); !slices.Equal(got, []string{"duration"}) {
		t.Errorf("missing = %v", got)
	}
	issues(shipping, vendors.AgreementIncomplete)

	hosting := vendors.Vendor{Name: "CloudBox", Role: vendors.Processor}
	ok(t, model.Create(ctx, &hosting))
	issues(hosting, vendors.AgreementMissing) // processors need a contract

	ads := vendors.Vendor{Name: "AdNet", Role: vendors.ThirdParty, CreatedAt: time.Now().AddDate(-4, 0, 0)}
	ok(t, model.Create(ctx, &ads))
	if ads.Risk != vendors.Medium {
		t.Errorf("default risk = %s", ads.Risk)
	}
	issues(ads, vendors.ReviewDue) // third parties need no contract
	if n := len(must(v.Report(ctx, true))); n != 3 {
		t.Errorf("report with issues = %d", n)
	}
	client.Command("us-privacy:vendors --issues").AssertSuccessful().
		AssertOutputContains("No signed contract").AssertOutputContains("3 vendor(s) with issues.")

	ok(t, vendors.Terminate(ctx, &shipping))
	issues(shipping, vendors.DataReturnPending)
	ok(t, vendors.ConfirmDataReturned(ctx, &shipping))
	issues(shipping)
	var names []string
	for _, a := range must(vendors.Active(ctx)) {
		names = append(names, a.Name)
	}
	if !slices.Equal(names, []string{"AdNet", "CloudBox"}) {
		t.Errorf("active = %v", names)
	}
	ok(t, vendors.MarkReviewed(ctx, &ads))
	issues(ads)
	rows := must(v.Report(ctx, false))
	if len(rows) != 3 || rows[2].NextReview != "" {
		t.Errorf("rows = %+v: terminated vendors are not reviewed", rows)
	}
}
