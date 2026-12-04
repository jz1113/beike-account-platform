package model

// CloudGpuActiveBatch 描述云卡当前正在执行的推理批次与去噪步进状态
type CloudGpuActiveBatch struct {
	BatchID     string  `json:"batchId"`
	Kind        string  `json:"kind"`
	BatchSize   int     `json:"batchSize"`
	Canvas      string  `json:"canvas"`
	Stage       string  `json:"stage"` // idle / queue_wait / text_encode / dit_denoise / vae_decode
	StepCurrent int     `json:"stepCurrent"`
	StepTotal   int     `json:"stepTotal"`
	ElapsedSec  float64 `json:"elapsedSec"`
	EtaSec      float64 `json:"etaSec"`
	ActiveLora  string  `json:"activeLora,omitempty"`
}

// CloudGpuNodeStatus 描述云端算力节点的实时硬件资源、队列与心跳状态
type CloudGpuNodeStatus struct {
	NodeID       string               `json:"nodeId"`
	NodeName     string               `json:"nodeName"`
	GpuName      string               `json:"gpuName"`
	Endpoint     string               `json:"endpoint"`
	Status       string               `json:"status"` // idle / running / offline / error
	Online       bool                 `json:"online"`
	VramUsedMiB  float64              `json:"vramUsedMiB"`
	VramTotalMiB float64              `json:"vramTotalMiB"`
	PeakVramMiB  float64              `json:"peakVramMiB"`
	GpuUtilPct   float64              `json:"gpuUtilPct"`
	TempC        float64              `json:"tempC"`
	PowerW       float64              `json:"powerW"`
	QueuedJobs   int                  `json:"queuedJobs"`
	ActiveBatch  *CloudGpuActiveBatch `json:"activeBatch,omitempty"`
	Stats        map[string]any       `json:"stats,omitempty"`
	SourceMode   string               `json:"sourceMode"` // direct_pull / push_telemetry
	HeartbeatAt  int64                `json:"heartbeatAt"`
	UpdatedAt    int64                `json:"updatedAt"`
}

// CloudGpuJob 描述异步批处理或清洗任务的总进度与吞吐指标
type CloudGpuJob struct {
	JobID       string         `json:"jobId"`
	NodeID      string         `json:"nodeId"`
	JobType     string         `json:"jobType"`
	Title       string         `json:"title"`
	Stage       string         `json:"stage"`
	Status      string         `json:"status"` // QUEUED / RUNNING / SUCCEEDED / FAILED / STOPPED
	DoneCount   int            `json:"doneCount"`
	TotalCount  int            `json:"totalCount"`
	CachedCount int            `json:"cachedCount"`
	GpuCount    int            `json:"gpuCount"`
	FailedCount int            `json:"failedCount"`
	Concurrency int            `json:"concurrency"`
	RatePerMin  float64        `json:"ratePerMin"`
	EtaSec      int64          `json:"etaSec"`
	Detail      map[string]any `json:"detail,omitempty"`
	ErrorMsg    string         `json:"errorMsg,omitempty"`
	StartedAt   int64          `json:"startedAt"`
	FinishedAt  int64          `json:"finishedAt"`
	UpdatedAt   int64          `json:"updatedAt"`
}

// CloudGpuLogEntry 描述云卡推理或异步批处理任务的单条实时日志
type CloudGpuLogEntry struct {
	ID        int64          `json:"id"`
	JobID     string         `json:"jobId"`
	NodeID    string         `json:"nodeId"`
	Source    string         `json:"source"` // cloud_gpu / distiller / system
	Level     string         `json:"level"`  // INFO / STEP / SUCCESS / WARN / ERROR
	Stage     string         `json:"stage"`
	Message   string         `json:"message"`
	Meta      map[string]any `json:"meta,omitempty"`
	CreatedAt int64          `json:"createdAt"`
}

// CloudGpuTelemetryReport 表示云端或本机采集器上报的增量状态与日志载荷
type CloudGpuTelemetryReport struct {
	Node *CloudGpuNodeStatus `json:"node,omitempty"`
	Job  *CloudGpuJob        `json:"job,omitempty"`
	Logs []CloudGpuLogEntry  `json:"logs,omitempty"`
}

// CloudGpuOverviewResponse 为管理后台「云卡日志」面板的聚合响应
type CloudGpuOverviewResponse struct {
	Nodes       []CloudGpuNodeStatus `json:"nodes"`
	Jobs        []CloudGpuJob        `json:"jobs"`
	Logs        []CloudGpuLogEntry   `json:"logs"`
	LatestLogID int64                `json:"latestLogId"`
	ServerTime  int64                `json:"serverTime"`
}
