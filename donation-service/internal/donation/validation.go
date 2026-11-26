package donation

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxDonorNameLen      = 100
	maxIdempotencyKeyLen = 100
)

// Até 8 dígitos inteiros e 2 decimais: cabe em NUMERIC(10,2). Não aceita sinal nem expoente.
var amountRe = regexp.MustCompile(`^\d{1,8}(\.\d{1,2})?$`)

func (r *CreateRequest) Normalize() {
	r.DonorName = strings.TrimSpace(r.DonorName)
}

// Validate devolve um mapa campo -> mensagem (vazio quando válido).
func (r CreateRequest) Validate() map[string]string {
	errs := map[string]string{}

	if r.NgoID <= 0 {
		errs["ngo_id"] = "deve ser um inteiro positivo"
	}

	amt := r.Amount.String()
	switch {
	case amt == "":
		errs["amount"] = "obrigatório"
	case !amountRe.MatchString(amt):
		errs["amount"] = "deve ser um número positivo com até 2 casas decimais e no máximo 99999999.99"
	default:
		if cents, _ := amountCents(amt); cents == 0 {
			errs["amount"] = "deve ser maior que zero"
		}
	}

	switch n := utf8.RuneCountInString(r.DonorName); {
	case n == 0:
		errs["donor_name"] = "obrigatório"
	case n > maxDonorNameLen:
		errs["donor_name"] = "máximo de 100 caracteres"
	}

	return errs
}

// Matches indica se a requisição é equivalente à doação já registrada
// (usado para validar reutilização de Idempotency-Key).
func (r CreateRequest) Matches(d Donation) bool {
	a, ok1 := amountCents(r.Amount.String())
	b, ok2 := amountCents(d.Amount.String())
	return ok1 && ok2 && a == b && r.NgoID == d.NgoID && r.DonorName == d.DonorName
}

// ValidIdempotencyKey aceita 1..100 caracteres ASCII visíveis.
func ValidIdempotencyKey(k string) bool {
	if k == "" || len(k) > maxIdempotencyKeyLen {
		return false
	}
	for i := 0; i < len(k); i++ {
		if k[i] < 0x21 || k[i] > 0x7e {
			return false
		}
	}
	return true
}

// amountCents converte "50.2" -> 5020 sem passar por ponto flutuante.
func amountCents(s string) (int64, bool) {
	intPart, frac, _ := strings.Cut(s, ".")
	if intPart == "" || len(frac) > 2 {
		return 0, false
	}
	frac += strings.Repeat("0", 2-len(frac))
	i, err := strconv.ParseInt(intPart, 10, 64)
	if err != nil {
		return 0, false
	}
	f, err := strconv.ParseInt(frac, 10, 64)
	if err != nil {
		return 0, false
	}
	return i*100 + f, true
}
