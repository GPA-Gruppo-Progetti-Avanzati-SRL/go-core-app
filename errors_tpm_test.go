package core

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/GPA-Gruppo-Progetti-Avanzati-SRL/tpm-common/util"
)

// Un core.Error si passa dove si aspetta un util.TpmError, e i getter leggono i campi del core.Error:
// la categoria è l'Ambit.
func TestError_SoddisfaTpmError(t *testing.T) {
	var te util.TpmError = AmbitErrors{Ambit: "go-core-x"}.Business("X-CODE").WithMessage("msg")

	if te.GetStatusCode() != 422 || te.GetErrCode() != "X-CODE" || te.GetCategory() != "go-core-x" {
		t.Errorf("getter = %d/%q/%q", te.GetStatusCode(), te.GetErrCode(), te.GetCategory())
	}
	if te.Error() != "msg" {
		t.Errorf("Error() = %q, deve restare il Message", te.Error())
	}
	if _, err := time.Parse(time.RFC3339, te.GetTs()); err != nil {
		t.Errorf("GetTs() = %q non è RFC3339: %v", te.GetTs(), err)
	}
	if got := TechnicalError().WithAmbit("dopo").GetCategory(); got != "dopo" {
		t.Errorf("GetCategory dopo WithAmbit = %q", got)
	}
}

func TestError_ErrorPolicyPerAmbit(t *testing.T) {
	ps := []util.OnCategoryErrorPolicy{{Category: "go-core-x", Policy: "exit"}}

	p, err := AmbitErrors{Ambit: "go-core-x"}.Tech("C").ErrorPolicy(ps, "continue")
	if err != nil || p != "exit" {
		t.Errorf("ambito in policy: %q, %v", p, err)
	}
	p, err = AmbitErrors{Ambit: "altro"}.Tech("C").ErrorPolicy(ps, "continue")
	if err != nil || p != "continue" {
		t.Errorf("ambito assente con default: %q, %v", p, err)
	}
	if _, err = (AmbitErrors{Ambit: "altro"}).Tech("C").ErrorPolicy(ps, ""); err == nil {
		t.Error("ambito assente senza default: atteso errore")
	}
}

// Il timestamp non è nel payload: il JSON resta {ambit, code, message}.
func TestError_TsNonSerializzato(t *testing.T) {
	b, err := json.Marshal(BusinessError().WithCode("C").WithMessage("m"))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"ambit":"","code":"C","message":"m"}` {
		t.Errorf("payload = %s", b)
	}
}

func TestFromTpm(t *testing.T) {
	if FromTpm(nil) != nil {
		t.Error("FromTpm(nil) deve essere nil")
	}

	cause := errors.New("nessun documento")
	tpm := util.NewTpmError(cause, util.WithStatusCode(http.StatusNotFound),
		util.WithErrCode("TPM-404"), util.WithCategory("tpm-mongo-common"))
	e := FromTpm(tpm)
	if e.StatusCode != 404 || e.Code != "TPM-404" || e.Ambit != "tpm-mongo-common" {
		t.Errorf("FromTpm = %d/%q/%q", e.StatusCode, e.Code, e.Ambit)
	}
	if e.Message != "nessun documento" {
		t.Errorf("Message = %q, atteso il testo della causa senza [categoria:codice]", e.Message)
	}
	if e.GetTs() != tpm.GetTs() {
		t.Errorf("ts = %q, atteso quello del TpmError %q", e.GetTs(), tpm.GetTs())
	}
	if !errors.Is(e, cause) {
		t.Error("la causa del TpmError deve restare raggiungibile")
	}
	var back util.TpmError
	if !errors.As(e.Unwrap(), &back) || back != tpm {
		t.Error("il TpmError originale deve essere la causa")
	}

	// Le categorie di gestione di tpm-common (e la vuota) non sono un ambito: resta AppName.
	for _, c := range []string{"", util.ErrorCategoryError, util.ErrorCategorySystem, util.ErrorCategoryFatal} {
		if got := FromTpm(util.NewTpmError(cause, util.WithCategory(c))).Ambit; got != AppName {
			t.Errorf("categoria %q → Ambit %q, atteso AppName %q", c, got, AppName)
		}
	}

	// Un core.Error nella catena è ritornato com'è; un errore qualsiasi diventa tecnico.
	ce := BusinessError().WithCode("MIO")
	if FromTpm(ce) != ce {
		t.Error("un *Error deve essere ritornato com'è")
	}
	if e := FromTpm(cause); e.StatusCode != 500 || e.Code != "TECH500" || !errors.Is(e, cause) {
		t.Errorf("errore generico → %d/%q", e.StatusCode, e.Code)
	}
}
