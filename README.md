![Laravel Go US Privacy Vendors](banners/laravel-go-us-privacy-vendors.png)

# Laravel Go US Privacy Vendors

[![Release](https://img.shields.io/github/v/release/jeffersongoncalves/laravel-go-us-privacy-vendors?style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-us-privacy-vendors/releases)
[![Tests](https://img.shields.io/github/actions/workflow/status/jeffersongoncalves/laravel-go-us-privacy-vendors/tests.yml?branch=main&label=tests&style=flat-square)](https://github.com/jeffersongoncalves/laravel-go-us-privacy-vendors/actions/workflows/tests.yml)
[![License](https://img.shields.io/github/license/jeffersongoncalves/laravel-go-us-privacy-vendors?style=flat-square)](LICENSE.md)

Vendor register under the US state privacy laws for [Laravel for Go](https://go.laravel.com): the processors and third parties you disclose personal data to, the controller-processor contract terms every state requires (e.g. Va. Code §59.1-579(B)), periodic reviews and offboarding. `Issues` tells what each vendor still owes.

Go port of [jeffersongoncalves/laravel-us-privacy-vendors](https://github.com/jeffersongoncalves/laravel-us-privacy-vendors).

> Laravel for Go is in beta (0.x). This module follows it and may break with it until 1.0.

## Installation

```bash
go get github.com/jeffersongoncalves/laravel-go-us-privacy-vendors
```

It adds the `us_privacy_vendors` migration and `us-privacy:vendors`.

```go
import vendors "github.com/jeffersongoncalves/laravel-go-us-privacy-vendors"

laravel.Options{
	Packages: []laravel.Package{vendors.New(func(cfg *vendors.Config) {
		cfg.ReviewMonths[vendors.High] = 6
	})},
}
```

`Config` holds the processor checklist (the ten statutory terms by default), the third-party checklist (empty by default) and the review interval per risk tier (36/24/12 months).

## Usage

```go
signed, _ := date.Parse("2026-01-10")
ship := vendors.Vendor{Name: "ShipFast", Role: vendors.Processor, Risk: vendors.High, DpaSignedAt: &signed}
model.Create(ctx, &ship)

v := vendors.From(ctx)
v.Issues(ctx, ship)                  // agreement_missing / expired / incomplete, review_due...
v.MissingChecklistItems(ship)        // terms not ticked yet
v.NextReviewAt(ship)
vendors.MarkReviewed(ctx, &ship)
vendors.Terminate(ctx, &ship)        // then it only owes data_return_pending
vendors.ConfirmDataReturned(ctx, &ship)
```

```bash
go run . us-privacy:vendors [--issues] [--json]
```

Errors come back as `error` (query errors).

## Testing

```bash
go test ./...
```

## License

The MIT License (MIT). See [LICENSE](LICENSE.md).
