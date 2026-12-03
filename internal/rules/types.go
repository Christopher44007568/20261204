package rules

// Level 是采购风险等级，数值越大控制越严格。
type Level int

const (
	LevelL1 Level = iota + 1
	LevelL2
	LevelL3
)

func (l Level) String() string {
	switch l {
	case LevelL1:
		return "L1"
	case LevelL2:
		return "L2"
	case LevelL3:
		return "L3"
	default:
		return "UNKNOWN"
	}
}

func (l Level) Label() string {
	switch l {
	case LevelL1:
		return "低风险"
	case LevelL2:
		return "中风险"
	case LevelL3:
		return "高风险"
	default:
		return "未知"
	}
}

const (
	PhaseDemand   = "demand"   // 需求环节
	PhaseContract = "contract" // 采购合同环节
	PhaseAccept   = "accept"   // 验收环节
)

const (
	CatGoods   = "goods"   // 货物
	CatService = "service" // 服务
	CatWorks   = "works"   // 工程
)

// ControlItem 描述一个合规控制项及其适用条件。
type ControlItem struct {
	ID              string `json:"id"`
	Phase           string `json:"phase"`
	Title           string `json:"title"`
	MinLevel        Level  `json:"minLevel"`
	Categories      []string
	Score           int    `json:"score"`
	RequiresExplain bool   `json:"requiresExplain"`
	ExplainLabel    string `json:"explainLabel"`
}

// Answer 是某个控制项当前的作答。
type Answer struct {
	Value   string `json:"value"`
	Explain string `json:"explain"`
}

// ItemState 是计算后单个控制项的可见/必填状态。
type ItemState struct {
	ControlItem
	Required bool `json:"required"`
	Visible  bool `json:"visible"`
	Answered bool `json:"answered"`
}

// EvaluateRequest 是风险评估入参，answers 按控制项 ID 携带历史作答。
type EvaluateRequest struct {
	Category string            `json:"category"`
	Amount   float64           `json:"amount"`
	Answers  map[string]Answer `json:"answers"`
}

// EvaluateResponse 返回风险分支、触发的附加说明与全部控制项状态。
type EvaluateResponse struct {
	Category           string      `json:"category"`
	Amount             float64     `json:"amount"`
	BaseLevel          Level       `json:"baseLevel"`
	RiskScore          int         `json:"riskScore"`
	ScoreLevel         Level       `json:"scoreLevel"`
	RiskLevel          Level       `json:"riskLevel"`
	RiskLabel          string      `json:"riskLabel"`
	RequiredExplainIDs []string    `json:"requiredExplainIds"`
	Items              []ItemState `json:"items"`
	RequiredIDs        []string    `json:"requiredIds"`
}

// SubmitRequest 是提交前的服务端复核入参。
type SubmitRequest struct {
	Category string            `json:"category"`
	Amount   float64           `json:"amount"`
	Answers  map[string]Answer `json:"answers"`
}

// SubmitResponse 给出提交校验结论和缺失项明细。
type SubmitResponse struct {
	Allowed   bool     `json:"allowed"`
	Reasons   []string `json:"reasons"`
	Missing   []string `json:"missing"`
	RiskLevel Level    `json:"riskLevel"`
}
