// Package usprivacyvendors is the vendor register under the US state privacy laws for Laravel for
// Go: the processors and third parties you disclose personal data to, the controller-processor
// contract terms every state requires (e.g. Va. Code §59.1-579(B)), periodic reviews and
// offboarding. Issues tells what each vendor still owes.
package usprivacyvendors

import (
	"context"
	"encoding/json"
	"flag"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/date"
	"go.laravel.com/db"
	"go.laravel.com/model"
	"go.laravel.com/schema"
)

// Role is who receives the personal data.
type Role string

const (
	// Processor processes personal data on your behalf, under a binding contract (every state).
	Processor Role = "processor"
	// ThirdParty is anyone else you disclose personal data to: list them in the privacy notice.
	ThirdParty Role = "third_party"
)

// RequiresContract reports whether the state laws require a written contract with the role.
func (r Role) RequiresContract() bool { return r == Processor }

// Risk sets how often the vendor is reviewed.
type Risk string

const (
	Low    Risk = "low"
	Medium Risk = "medium"
	High   Risk = "high"
)

// Issue is a gap to fix.
type Issue string

const (
	AgreementMissing    Issue = "agreement_missing"
	AgreementExpired    Issue = "agreement_expired"
	AgreementIncomplete Issue = "agreement_incomplete"
	ReviewDue           Issue = "review_due"
	DataReturnPending   Issue = "data_return_pending"
)

var descriptions = map[Issue]string{
	AgreementMissing:    "No signed contract",
	AgreementExpired:    "The contract has expired",
	AgreementIncomplete: "The contract misses required terms",
	ReviewDue:           "Periodic review is due",
	DataReturnPending:   "Relationship ended, data deletion or return not confirmed",
}

// Description is the issue in words.
func (i Issue) Description() string { return descriptions[i] }

// Vendor is someone you disclose personal data to: a processor or a third party.
type Vendor struct {
	ID       int64
	Name     string
	Role     Role
	Services *string
	// BusinessPurpose is the purpose of the processing the contract describes.
	BusinessPurpose *string
	DataCategories  *db.JSON[[]string]
	// Risk is medium when empty.
	Risk         Risk
	DpaSignedAt  *date.Date
	DpaExpiresAt *date.Date
	// DpaChecklist is checklist key => ticked.
	DpaChecklist   *db.JSON[map[string]bool]
	Contact        *string
	ReviewedAt     *time.Time
	TerminatedAt   *time.Time
	DataReturnedAt *time.Time
	Notes          *string
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

func (Vendor) TableName() string { return "us_privacy_vendors" }

// Creating fills the default risk.
func (v *Vendor) Creating(context.Context) error {
	if v.Risk == "" {
		v.Risk = Medium
	}
	return nil
}

// ChecklistItem is a term a contract must contain.
type ChecklistItem struct{ Key, Text string }

// Config is the contract checklists and the review intervals.
type Config struct {
	// ProcessorChecklist is the terms the controller-processor contract must contain.
	ProcessorChecklist []ChecklistItem
	// ThirdPartyChecklist is the terms you agreed with third parties (no statutory terms: empty by
	// default).
	ThirdPartyChecklist []ChecklistItem
	// ReviewMonths between reviews, per risk tier (12 when missing).
	ReviewMonths map[Risk]int
}

// DefaultConfig is the terms every state requires (e.g. Va. Code §59.1-579(B)) and reviews every
// 36/24/12 months.
func DefaultConfig() Config {
	return Config{
		ProcessorChecklist: []ChecklistItem{
			{"instructions", "Sets out the instructions for processing the data"},
			{"nature_and_purpose", "Describes the nature and purpose of the processing"},
			{"data_types", "Lists the types of personal data processed"},
			{"duration", "States the duration of the processing"},
			{"rights_and_obligations", "States the rights and obligations of both parties"},
			{"confidentiality", "Binds every person processing the data to a duty of confidentiality"},
			{"delete_or_return", "Requires deleting or returning the data at the end of the services, unless the law requires keeping it"},
			{"compliance_information", "Makes available the information needed to demonstrate compliance"},
			{"assessments", "Allows and cooperates with reasonable assessments or audits, or provides an independent audit report"},
			{"subcontractors", "Binds subcontractors to the same obligations by written contract, after notice and an opportunity to object"},
		},
		ReviewMonths: map[Risk]int{Low: 36, Medium: 24, High: 12},
	}
}

// Package registers the us_privacy_vendors migration and us-privacy:vendors.
type Package struct {
	configure []func(cfg *Config)
	config    Config
}

// New returns the package.
func New(configure ...func(cfg *Config)) *Package {
	p := &Package{configure: configure, config: DefaultConfig()}
	for _, c := range configure {
		c(&p.config)
	}
	return p
}

// Register adds the migration, the command and the service.
func (p *Package) Register(app *laravel.Registrar) error {
	cfg := DefaultConfig()
	for _, c := range p.configure {
		c(&cfg)
	}
	p.config = cfg
	app.Services(p)
	app.Migrations(Migrations...)
	app.Commands(&VendorsCommand{})
	return nil
}

// From resolves the registered service.
func From(ctx context.Context) *Package { return laravel.ServicesOf[*Package](ctx) }

// Checklist is the contract terms a role requires.
func (p *Package) Checklist(r Role) []ChecklistItem {
	if r == Processor {
		return p.config.ProcessorChecklist
	}
	return p.config.ThirdPartyChecklist
}

// MissingChecklistItems lists the keys of the terms the vendor's role requires that are not
// ticked yet.
func (p *Package) MissingChecklistItems(v Vendor) []string {
	missing := []string{}
	for _, item := range p.Checklist(v.Role) {
		if v.DpaChecklist == nil || !v.DpaChecklist.V[item.Key] {
			missing = append(missing, item.Key)
		}
	}
	return missing
}

// NextReviewAt is the last review (or the creation) plus the risk tier's interval.
func (p *Package) NextReviewAt(v Vendor) time.Time {
	months, ok := p.config.ReviewMonths[v.Risk]
	if !ok {
		months = 12
	}
	from := v.CreatedAt
	if v.ReviewedAt != nil {
		from = *v.ReviewedAt
	}
	return from.AddDate(0, months, 0)
}

// Issues lists the gaps to fix. An ended relationship only owes the confirmation that the data
// was deleted or returned.
func (p *Package) Issues(ctx context.Context, v Vendor) []Issue {
	issues := []Issue{}
	if v.TerminatedAt != nil {
		if v.DataReturnedAt == nil {
			issues = append(issues, DataReturnPending)
		}
		return issues
	}
	switch {
	case v.DpaSignedAt == nil && v.Role.RequiresContract():
		issues = append(issues, AgreementMissing)
	case v.DpaSignedAt != nil && v.DpaExpiresAt != nil && v.DpaExpiresAt.Before(date.Today(ctx)):
		issues = append(issues, AgreementExpired)
	}
	if v.DpaSignedAt != nil && len(p.MissingChecklistItems(v)) > 0 {
		issues = append(issues, AgreementIncomplete)
	}
	if p.NextReviewAt(v).Before(date.Now(ctx)) {
		issues = append(issues, ReviewDue)
	}
	return issues
}

// Active returns the vendors not terminated, by name.
func Active(ctx context.Context) ([]Vendor, error) {
	return model.Query[Vendor]().WhereNull("terminated_at").OrderBy("name").Get(ctx)
}

// MarkReviewed records a review now.
func MarkReviewed(ctx context.Context, v *Vendor) error {
	return model.Update(ctx, v, db.Values{"reviewed_at": date.Now(ctx)})
}

// Terminate records that the contract ended.
func Terminate(ctx context.Context, v *Vendor) error {
	return model.Update(ctx, v, db.Values{"terminated_at": date.Now(ctx)})
}

// ConfirmDataReturned records that the vendor deleted or returned the data.
func ConfirmDataReturned(ctx context.Context, v *Vendor) error {
	return model.Update(ctx, v, db.Values{"data_returned_at": date.Now(ctx)})
}

// Row is one row of the us-privacy:vendors report.
type Row struct {
	ID         int64   `json:"id"`
	Name       string  `json:"name"`
	Role       Role    `json:"role"`
	Risk       Risk    `json:"risk"`
	NextReview string  `json:"next_review,omitempty"`
	Issues     []Issue `json:"issues"`
}

// Report lists every vendor (or only those with issues), by name.
func (p *Package) Report(ctx context.Context, onlyIssues bool) ([]Row, error) {
	vendors, err := model.Query[Vendor]().OrderBy("name").Get(ctx)
	if err != nil {
		return nil, err
	}
	rows := []Row{}
	for _, v := range vendors {
		row := Row{ID: v.ID, Name: v.Name, Role: v.Role, Risk: v.Risk, Issues: p.Issues(ctx, v)}
		if v.TerminatedAt == nil {
			row.NextReview = p.NextReviewAt(v).Format(time.DateOnly)
		}
		if !onlyIssues || len(row.Issues) > 0 {
			rows = append(rows, row)
		}
	}
	return rows, nil
}

// VendorsCommand is us-privacy:vendors [--json] [--issues].
type VendorsCommand struct{ json, issues bool }

func (*VendorsCommand) Name() string { return "us-privacy:vendors" }
func (*VendorsCommand) Description() string {
	return "List the processors and third parties you disclose personal data to and what each one still owes"
}
func (c *VendorsCommand) Flags(flags *flag.FlagSet) {
	flags.BoolVar(&c.json, "json", false, "Output as JSON")
	flags.BoolVar(&c.issues, "issues", false, "Only vendors with issues")
}
func (c *VendorsCommand) Run(ctx context.Context, out *console.Console) error {
	rows, err := From(ctx).Report(ctx, c.issues)
	if err != nil {
		return err
	}
	if c.json {
		b, err := json.MarshalIndent(rows, "", "  ")
		if err != nil {
			return err
		}
		out.Line(string(b))
		return nil
	}
	if len(rows) == 0 {
		out.Info("No vendors to show.")
		return nil
	}
	withIssues := 0
	for _, row := range rows {
		next := row.NextReview
		if next == "" {
			next = "-"
		}
		out.Linef("#%d %s (%s, %s risk) next review: %s", row.ID, row.Name, row.Role, row.Risk, next)
		for _, issue := range row.Issues {
			out.Linef("    - %s", issue.Description())
		}
		if len(row.Issues) > 0 {
			withIssues++
		}
	}
	if withIssues > 0 {
		out.Linef("%d vendor(s) with issues.", withIssues)
	}
	return nil
}

// Migrations creates us_privacy_vendors; Register adds it.
var Migrations = []db.Migration{{Name: "2026_12_07_997000_create_us_privacy_vendors_table", Run: func(ctx context.Context) error {
	return schema.Create(ctx, "us_privacy_vendors", func(t *schema.Blueprint) {
		t.ID()
		t.String("name")
		t.String("role")
		t.Text("services").Nullable()
		t.Text("business_purpose").Nullable()
		t.JSON("data_categories").Nullable()
		t.String("risk").Default("medium")
		t.Date("dpa_signed_at").Nullable()
		t.Date("dpa_expires_at").Nullable()
		t.JSON("dpa_checklist").Nullable()
		t.String("contact").Nullable()
		t.Timestamp("reviewed_at").Nullable()
		t.Timestamp("terminated_at").Nullable()
		t.Timestamp("data_returned_at").Nullable()
		t.Text("notes").Nullable()
		t.Timestamps()
	})
}}}
