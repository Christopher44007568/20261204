package rules

import (
	"testing"

	"contractreview/internal/domain"
)

func TestFinanceBoundaryStrictGreater(t *testing.T) {
	at100k := Evaluate(Input{ContractType: domain.TypePurchase, Amount: 100_000, CounterpartyType: domain.PartyEnterprise})
	if hasStep(at100k.Steps, StepFinance) {
		t.Fatal("10万整不应触发财务审查（严格大于）")
	}
	over100k := Evaluate(Input{ContractType: domain.TypePurchase, Amount: 100_001, CounterpartyType: domain.PartyEnterprise})
	if !hasStep(over100k.Steps, StepFinance) {
		t.Fatal("10万零1元应触发财务审查")
	}
	if !hasMaterial(over100k.Materials, MatBudgetProof) {
		t.Fatal("财务路径应要求预算证明")
	}
}

func TestLegalBoundaryAndPartyDrivenPath(t *testing.T) {
	under1m := Evaluate(Input{ContractType: domain.TypeService, Amount: 800_000, CounterpartyType: domain.PartyEnterprise})
	if hasStep(under1m.Steps, StepLegal) {
		t.Fatal("中额企业服务合同不应启用法务步骤")
	}
	gov := Evaluate(Input{ContractType: domain.TypeService, Amount: 800_000, CounterpartyType: domain.PartyGovernment})
	if !hasStep(gov.Steps, StepLegal) || !hasMaterial(gov.Materials, MatGovApproval) {
		t.Fatal("政府机关对方应启用法务并要求政府审批文件")
	}
	foreign := Evaluate(Input{ContractType: domain.TypeService, Amount: 600_000, CounterpartyType: domain.PartyForeign})
	if !hasStep(foreign.Steps, StepRisk) || !hasMaterial(foreign.Materials, MatForeignCert) {
		t.Fatal("境外主体应触发风控与公证认证材料")
	}
}

func TestRealEstateAndIndividual(t *testing.T) {
	re := Evaluate(Input{ContractType: domain.TypeRealEstate, Amount: 50_000, CounterpartyType: domain.PartyEnterprise})
	if !hasMaterial(re.Materials, MatPropertyCert) {
		t.Fatal("不动产合同应要求权属证明")
	}
	ind := Evaluate(Input{ContractType: domain.TypeService, Amount: 10_000, CounterpartyType: domain.PartyIndividual})
	if !hasMaterial(ind.Materials, MatIDProof) || hasMaterial(ind.Materials, MatBusinessLic) {
		t.Fatal("自然人应要求身份证明且不要求营业执照")
	}
}

func TestPathKeyChanges(t *testing.T) {
	a := Evaluate(Input{ContractType: domain.TypeService, Amount: 800_000, CounterpartyType: domain.PartyEnterprise})
	b := Evaluate(Input{ContractType: domain.TypeService, Amount: 1_200_000, CounterpartyType: domain.PartyForeign})
	if a.PathKey == b.PathKey {
		t.Fatal("金额档位与主体同时变化时路径键必须不同")
	}
}

func hasStep(steps []domain.ReviewStep, code string) bool {
	for _, s := range steps {
		if s.Code == code {
			return s.Active
		}
	}
	return false
}

func hasMaterial(mats []domain.Material, code string) bool {
	for _, m := range mats {
		if m.Code == code {
			return true
		}
	}
	return false
}
