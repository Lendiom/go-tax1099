package tax1099

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func Test_tax1099Impl_Get1098Details(t *testing.T) {
	// page builds the provider's answer holding the given form ids out of total.
	page := func(total int, ids ...int) string {
		items := make([]string, len(ids))
		for i, id := range ids {
			items[i] = fmt.Sprintf(`{"formId":%d,"acctNo":"ACCT%d","taxYear":"2025","mortgageInterest":1234.56,"formStatus":"Not Submitted","createdDate":"2026-12-31T07:49:56.823","recipientInfo":{"firstName":"Ruth","lastNameOrBusinessName":"Delgado","recipientTin":"900551003"}}`, id, id)
		}

		return fmt.Sprintf(`{"result":{"payerInfo":{"payerTin":"201232196"},"items":[%s]},"totalCount":%d,"message":"Request successful","statusCode":200,"isError":false}`, strings.Join(items, ","), total)
	}
	valid := Get1098DetailsRequest{PayerTin: "201232196", TaxYear: "2025", Status: FormStatusNotSubmitted}

	type answer struct {
		status int
		body   string
	}

	tests := []struct {
		name      string
		env       Environment
		payload   Get1098DetailsRequest
		answers   []answer
		wantIDs   []int
		wantSkips []int
		wantURL   string
		wantErr   string
		wantErrIs error
	}{
		{name: "success: every form in one answer", payload: valid, answers: []answer{{200, page(2, 1, 2)}}, wantIDs: []int{1, 2}, wantSkips: []int{0}, wantURL: "https://apiforms.1099cloud.com/api/v1/forms/1098/getformdetails"},
		{name: "success: production path", env: EnvironmentProduction, payload: valid, answers: []answer{{200, page(1, 1)}}, wantIDs: []int{1}, wantSkips: []int{0}, wantURL: "https://form1098.tax1099.com/api/v1/form/1098/getformdetails"},
		{name: "success: reads every page", payload: valid, answers: []answer{{200, page(3, 1, 2)}, {200, page(3, 3)}}, wantIDs: []int{1, 2, 3}, wantSkips: []int{0, 2}},
		{name: "success: no forms", payload: valid, answers: []answer{{200, `{"result":null,"totalCount":0,"message":"Forms not found","statusCode":200,"isError":false}`}}, wantIDs: []int{}, wantSkips: []int{0}},
		{name: "error: a page that repeats the last one never completes", payload: valid, answers: []answer{{200, page(3, 1, 2)}, {200, page(3, 1, 2)}}, wantSkips: []int{0, 2}, wantErr: "2 of 3 forms"},
		{name: "error: forms counted but missing", payload: valid, answers: []answer{{200, page(2)}}, wantSkips: []int{0}, wantErr: "0 of 2 forms"},
		{name: "error: unknown payer", payload: valid, answers: []answer{{400, `{"message":"validation errors","validationErrors":[{"field":"PayerTin","message":"The user doesn't have access/invalid payer TIN for the payers with TINs : 201232196."}]}`}}, wantSkips: []int{0}, wantErrIs: ErrPayerNotFound},
		{name: "error: provider down", payload: valid, answers: []answer{{502, "bad gateway"}}, wantSkips: []int{0}, wantErr: "status code 502"},
		{name: "error: missing endpoint is not an empty result", payload: valid, answers: []answer{{404, ""}}, wantSkips: []int{0}, wantErr: "status code 404"},
		{name: "error: error envelope inside a 200", payload: valid, answers: []answer{{200, `{"result":null,"totalCount":0,"message":"no access to 201232196","statusCode":401,"isError":true}`}}, wantSkips: []int{0}, wantErr: "no access to *****2196"},
		{name: "error: empty answer", payload: valid, answers: []answer{{200, `{}`}}, wantSkips: []int{0}, wantErr: "status 0"},
		{name: "error: missing payer", payload: Get1098DetailsRequest{TaxYear: "2025", Status: FormStatusSubmitted}, wantErr: "payerTin and taxYear must be provided"},
		{name: "error: missing status", payload: Get1098DetailsRequest{PayerTin: "201232196", TaxYear: "2025"}, wantErr: "status must be"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var logs bytes.Buffer
			previous := slog.Default()
			slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
			defer slog.SetDefault(previous)

			var skips []int
			var url string
			ta := &tax1099Impl{env: tt.env, tokenExpiresAt: time.Now().Add(time.Hour), client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
				var sent map[string]any
				if err := json.NewDecoder(r.Body).Decode(&sent); err != nil {
					t.Fatal(err)
				}
				if sent["payerTin"] != "201232196" || sent["taxYear"] != "2025" || sent["status"] != "Not Submitted" || sent["take"] != float64(detailsPageSize) {
					t.Errorf("unexpected request %v", sent)
				}
				if len(skips) == len(tt.answers) {
					t.Fatal("more requests than expected")
				}

				next := tt.answers[len(skips)]
				skips = append(skips, int(sent["skip"].(float64)))
				url = r.URL.String()

				return &http.Response{StatusCode: next.status, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(next.body))}, nil
			})}}

			got, err := ta.Get1098Details(context.Background(), tt.payload)
			if fmt.Sprint(skips) != fmt.Sprint(tt.wantSkips) {
				t.Errorf("skips = %v, want %v", skips, tt.wantSkips)
			}
			if tt.wantURL != "" && url != tt.wantURL {
				t.Errorf("url = %s, want %s", url, tt.wantURL)
			}
			for _, tin := range []string{"201232196", "900551003"} {
				if strings.Contains(logs.String(), tin) || (err != nil && strings.Contains(err.Error(), tin)) {
					t.Errorf("a tin was logged or returned: %v\n%s", err, logs.String())
				}
			}

			if tt.wantErr != "" || tt.wantErrIs != nil {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || (tt.wantErrIs != nil && !errors.Is(err, tt.wantErrIs)) {
					t.Fatalf("error = %v, want %q %v", err, tt.wantErr, tt.wantErrIs)
				}
				return
			}

			if err != nil {
				t.Fatal(err)
			}
			ids := []int{}
			for _, form := range got {
				ids = append(ids, form.FormID)
			}
			if fmt.Sprint(ids) != fmt.Sprint(tt.wantIDs) {
				t.Errorf("ids = %v, want %v", ids, tt.wantIDs)
			}
			if len(got) > 0 && (got[0].AcctNo != "ACCT1" || got[0].MortgageInterest != 1234.56 || got[0].RecipientInfo.LastNameOrBusinessName != "Delgado" || got[0].CreatedDate == "") {
				t.Errorf("unexpected details %+v", got[0])
			}
		})
	}
}

func Test_maskTins(t *testing.T) {
	tests := []struct{ name, in, want string }{
		{"plain", "TINs : 201232196.", "TINs : *****2196."},
		{"ssn", "900-55-1003 is invalid", "*****1003 is invalid"},
		{"ein", "20-1232196 is invalid", "*****2196 is invalid"},
		{"other numbers stay", "form 2598572, zip 78701-1234, phone 5125550100", "form 2598572, zip 78701-1234, phone 5125550100"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := maskTins(tt.in); got != tt.want {
				t.Errorf("maskTins() = %q, want %q", got, tt.want)
			}
		})
	}
}
