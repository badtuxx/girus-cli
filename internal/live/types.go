// Package live conversa com o acompanhamento ao vivo do backend do Girus.
package live

// Os tempos são milissegundos desde o início da sessão, iguais aos da tela web.

type Node struct {
	Name  string `json:"name"`
	Ready bool   `json:"ready"`
}

type Pod struct {
	Name      string `json:"name"`
	Node      string `json:"node"`
	App       string `json:"app"`
	Status    string `json:"status"`
	Ready     bool   `json:"ready"`
	Restarts  int    `json:"restarts"`
	Image     string `json:"image"`
	InService bool   `json:"inService"`
}

type Frame struct {
	T         int64  `json:"t"`
	Nodes     []Node `json:"nodes"`
	Pods      []Pod  `json:"pods"`
	Desired   int    `json:"desired"`
	Ready     int    `json:"ready"`
	Endpoints int    `json:"endpoints"`
	DNS       int    `json:"dns"`
}

type Probe struct {
	T   int64  `json:"t"`
	OK  bool   `json:"ok"`
	MS  int64  `json:"ms"`
	Err string `json:"err"`
}

type Mark struct {
	T    int64  `json:"t"`
	Kind string `json:"kind"`
	Text string `json:"text"`
}

// Etapas do incidente. Quem decide é a medição do backend, não o aluno.
const (
	StageOpen      = "open"
	StageAck       = "ack"
	StageMitigated = "mitigated"
	StageResolved  = "resolved"
	StageClosed    = "closed"
)

type Postmortem struct {
	Impact     string `json:"impact"`
	RootCause  string `json:"rootCause"`
	Prevention string `json:"prevention"`
}

type Incident struct {
	Number      int         `json:"number"`
	Alert       string      `json:"alert"`
	Detail      string      `json:"detail"`
	Stage       string      `json:"stage"`
	OpenedAt    int64       `json:"openedAt"`
	AckAt       int64       `json:"ackAt"`
	MitigatedAt int64       `json:"mitigatedAt"`
	ResolvedAt  int64       `json:"resolvedAt"`
	Tips        []string    `json:"tips"`
	TipsLeft    int         `json:"tipsLeft"`
	Failed      int         `json:"failed"`
	Postmortem  *Postmortem `json:"postmortem"`
	Cause       string      `json:"cause"`
	Lesson      string      `json:"lesson"`
}

type State struct {
	Status    string    `json:"status"`
	Message   string    `json:"message"`
	Namespace string    `json:"namespace"`
	Pod       string    `json:"pod"`
	Hint      string    `json:"hint"`
	OnCall    bool      `json:"onCall"`
	Incident  *Incident `json:"incident"`
}

type message struct {
	Type   string  `json:"type"`
	Now    int64   `json:"now"`
	Frame  *Frame  `json:"frame"`
	Probe  *Probe  `json:"probe"`
	Mark   *Mark   `json:"mark"`
	State  *State  `json:"state"`
	Error  string  `json:"error"`
	Frames []Frame `json:"frames"`
	Probes []Probe `json:"probes"`
	Marks  []Mark  `json:"marks"`
}

// Action é um pedido do aluno ao backend
type Action struct {
	Action     string      `json:"action"`
	Text       string      `json:"text,omitempty"`
	Postmortem *Postmortem `json:"postmortem,omitempty"`
}
