package donation

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidateAmount(t *testing.T) {
	cases := []struct {
		amount string
		valid  bool
	}{
		{"50", true},
		{"50.2", true},
		{"50.25", true},
		{"0.01", true},
		{"99999999.99", true},
		{"0", false},
		{"0.00", false},
		{"-5", false},
		{"50.255", false},
		{"1e3", false},
		{"123456789", false},
		{"", false},
	}
	for _, c := range cases {
		req := CreateRequest{NgoID: 1, Amount: json.Number(c.amount), DonorName: "Ana"}
		_, hasErr := req.Validate()["amount"]
		if hasErr == c.valid {
			t.Errorf("amount %q: valid=%v, esperado %v", c.amount, !hasErr, c.valid)
		}
	}
}

func TestValidateOtherFields(t *testing.T) {
	req := CreateRequest{NgoID: 0, Amount: "10", DonorName: "   "}
	req.Normalize()
	errs := req.Validate()
	if _, ok := errs["ngo_id"]; !ok {
		t.Error("esperava erro em ngo_id")
	}
	if _, ok := errs["donor_name"]; !ok {
		t.Error("esperava erro em donor_name vazio")
	}

	req = CreateRequest{NgoID: 1, Amount: "10", DonorName: strings.Repeat("á", 101)}
	if _, ok := req.Validate()["donor_name"]; !ok {
		t.Error("esperava erro em donor_name com 101 caracteres")
	}
	req.DonorName = strings.Repeat("á", 100)
	if errs := req.Validate(); len(errs) != 0 {
		t.Errorf("100 caracteres multibyte deveriam ser válidos: %v", errs)
	}
}

func TestMatches(t *testing.T) {
	d := Donation{NgoID: 1, Amount: "50.20", DonorName: "Ana"}
	if !(CreateRequest{NgoID: 1, Amount: "50.2", DonorName: "Ana"}).Matches(d) {
		t.Error("50.2 deveria equivaler a 50.20")
	}
	if (CreateRequest{NgoID: 1, Amount: "50.21", DonorName: "Ana"}).Matches(d) {
		t.Error("valores diferentes não deveriam bater")
	}
	if (CreateRequest{NgoID: 2, Amount: "50.20", DonorName: "Ana"}).Matches(d) {
		t.Error("ngo_id diferente não deveria bater")
	}
}

func TestValidIdempotencyKey(t *testing.T) {
	if !ValidIdempotencyKey("abc-123_XYZ") {
		t.Error("chave simples deveria ser válida")
	}
	for _, k := range []string{"", "com espaço", "acentuação", strings.Repeat("a", 101)} {
		if ValidIdempotencyKey(k) {
			t.Errorf("chave %q deveria ser inválida", k)
		}
	}
}
