package simulator

import "testing"

func TestRunAllPathsMeetExpectations(t *testing.T) {
	reports := New().RunAll()
	if len(reports) != 7 {
		t.Fatalf("模拟路径数 = %d，期望 7", len(reports))
	}
	for _, r := range reports {
		if r.Outcome != OutcomeExpected {
			t.Errorf("路径 %s 出现不符合预期的断言:", r.Path)
			for _, a := range r.Assertions {
				t.Errorf("  %s", a)
			}
		}
		if len(r.Steps) == 0 || len(r.Assertions) == 0 {
			t.Errorf("路径 %s 缺少步骤或断言", r.Path)
		}
	}
}
