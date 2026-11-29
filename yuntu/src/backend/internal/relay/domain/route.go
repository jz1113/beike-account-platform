package domain

// RouteRequest 描述业务处理器发起统一调度所需参数。
type RouteRequest struct {
	UserID             string
	Modality           string // multimodal | image | video | voice
	RawModel           string
	CustomBaseURL      string
	CustomAPIKey       string
	CustomProtocol     string
	RelayMode          string // platform_first | byok_first
	SubmissionID       string
	ReceiptFingerprint string  // Optional immutable media request digest, for receipt-only recovery.
	EstimatedUnits     float64 // 生图张数/视频秒数（默认 1 或实际 duration）
	MaxPromptToks      int64   // 对话预估最大输入 token（默认 4096）
	MaxOutputToks      int64   // 对话预估最大输出 token（默认 2048）
	ExcludeChans       []string
	AllowInsecure      bool
	Endpoint           string
	ClientIP           string
}

// ResolvedRoute 描述裁决后的上游调用凭证及关联预扣记录。
type ResolvedRoute struct {
	Mode             string // byok | platform
	UserID           string
	KeyID            string
	ChannelID        string
	ChannelName      string
	ChannelKeyIndex  int
	ReservationID    string
	MediaRecordID    string // Owned local receipt bound before dispatch.
	SubmissionID     string
	CanonicalModel   string
	UpstreamModel    string
	Modality         string
	Protocol         string
	EndpointOverride string
	Endpoint         string
	ClientIP         string
	BaseURL          string
	APIKey           string
	ReservedMicros   int64
	PinnedQuery      string
}

// Settlement 描述调用完成后用于对账结算的实耗结果。
type Settlement struct {
	Success          bool
	Usage            map[string]any
	RawUpstreamCost  float64
	RawCurrency      string
	ActualUnits      float64
	PromptTokens     int64
	CompletionTokens int64
	LatencyMs        int
	ErrorMessage     string
}
