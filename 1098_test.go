package tax1099

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Test_tax1099Impl_1098Addresses pins where filings go, from the endpoint list Tax1099 publishes.
func Test_tax1099Impl_1098Addresses(t *testing.T) {
	validate := func(ta *tax1099Impl) error {
		_, err := ta.Validate1098(context.Background(), Submit1098Request{})
		return err
	}
	importForms := func(ta *tax1099Impl) error {
		_, err := ta.Import1098(context.Background(), Submit1098Request{})
		return err
	}

	tests := []struct {
		name string
		env  Environment
		call func(*tax1099Impl) error
		want string
	}{
		{name: "validate in staging", env: EnvironmentStaging, call: validate, want: "https://apiforms.1099cloud.com/api/v1/forms/1098/validate"},
		{name: "validate in production", env: EnvironmentProduction, call: validate, want: "https://forms.tax1099.com/api/v1/forms/1098/validate"},
		{name: "import in staging", env: EnvironmentStaging, call: importForms, want: "https://apiforms.1099cloud.com/api/v1/forms/importonly/1098"},
		{name: "import in production", env: EnvironmentProduction, call: importForms, want: "https://forms.tax1099.com/api/v1/forms/importonly/1098"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var got string
			ta := &tax1099Impl{
				env:            tt.env,
				token:          "token",
				tokenExpiresAt: time.Now().Add(time.Hour),
				client: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
					got = r.URL.String()
					return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader("{}")), Header: http.Header{}}, nil
				})},
			}

			if err := tt.call(ta); err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("sent to %s, want %s", got, tt.want)
			}
		})
	}
}
