package tax1099

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
)

// ErrPayerNotFound means the account has no payer with the TIN, so nothing was ever filed under it.
var ErrPayerNotFound = errors.New("no payer with this tin")

// detailsPageSize is sent because the provider requires skip and take. Staging was seen to ignore
// both and return every form, which Get1098Details allows for.
const detailsPageSize = 100

// Get1098DetailsRequest selects a payer's 1098s for one year. All three fields are required.
type Get1098DetailsRequest struct {
	PayerTin string     `json:"payerTin"` //PayerTin is the lender's TIN with no dashes
	TaxYear  string     `json:"taxYear"`
	Status   FormStatus `json:"status"`
}

type get1098DetailsPage struct {
	Get1098DetailsRequest
	Skip int `json:"skip"`
	Take int `json:"take"`
}

type get1098DetailsResponse struct {
	Result struct {
		Items []Form1098Details `json:"items"`
	} `json:"result"`
	TotalCount int    `json:"totalCount"`
	Message    string `json:"message"`
	StatusCode int    `json:"statusCode"`
	IsError    bool   `json:"isError"`
}

// Form1098Details is a 1098 the provider has. It leaves out the recipient's TIN and address.
type Form1098Details struct {
	FormID           int                  `json:"formId"` //FormID is the ID Import1098 returned
	AcctNo           string               `json:"acctNo"`
	TaxYear          string               `json:"taxYear"`
	MortgageInterest float64              `json:"mortgageInterest"`
	FormStatus       FormStatus           `json:"formStatus"`
	CreatedDate      string               `json:"createdDate"` //CreatedDate is Pacific time, without a zone
	RecipientInfo    Form1098DetailsNames `json:"recipientInfo"`
}

type Form1098DetailsNames struct {
	FirstName              string `json:"firstName"`
	MiddleName             string `json:"middleName"`
	LastNameOrBusinessName string `json:"lastNameOrBusinessName"`
}

// Get1098Details returns every 1098 the payer has for the year in the given status. An empty result
// means the provider answered and has none. Anything short of the full list is an error.
func (t *tax1099Impl) Get1098Details(ctx context.Context, payload Get1098DetailsRequest) ([]Form1098Details, error) {
	const op = "tax1099.get_1098_details"

	if payload.PayerTin == "" || payload.TaxYear == "" {
		return nil, fmt.Errorf("payerTin and taxYear must be provided")
	}

	// the provider answers an unknown status as if there were no forms
	if payload.Status != FormStatusNotSubmitted && payload.Status != FormStatusSubmitted {
		return nil, fmt.Errorf("status must be %q or %q", FormStatusNotSubmitted, FormStatusSubmitted)
	}

	urlPart := "forms/1098/getformdetails"
	if t.isProduction() {
		urlPart = "form/1098/getformdetails"
	}

	forms := []Form1098Details{}
	seen := map[int]bool{}

	for {
		var res get1098DetailsResponse
		page := get1098DetailsPage{Get1098DetailsRequest: payload, Skip: len(forms), Take: detailsPageSize}
		if err := t.post(ctx, op, t.generateFullUrl(Url1098, urlPart), page, &res); err != nil {
			if strings.Contains(err.Error(), "invalid payer TIN") {
				return nil, ErrPayerNotFound
			}

			return nil, err
		}

		if res.IsError || res.StatusCode != 200 {
			return nil, fmt.Errorf("form details returned status %d: %s", res.StatusCode, maskTins(res.Message))
		}

		before := len(forms)
		for _, form := range res.Result.Items {
			if !seen[form.FormID] {
				seen[form.FormID] = true
				forms = append(forms, form)
			}
		}

		if len(forms) >= res.TotalCount {
			break
		}

		if len(forms) == before {
			return nil, fmt.Errorf("form details returned %d of %d forms", len(forms), res.TotalCount)
		}
	}

	slog.InfoContext(ctx, "...1098 form details retrieved",
		slog.String("component", component),
		slog.String("op", op),
		slog.Int("count", len(forms)),
	)

	return forms, nil
}

var tinPattern = regexp.MustCompile(`\b(\d{3}-\d{2}-|\d{2}-\d{3}|\d{5})(\d{4})\b`)

// maskTins leaves the last four digits of any TIN the provider repeats back.
func maskTins(s string) string {
	return tinPattern.ReplaceAllString(s, "*****$2")
}
