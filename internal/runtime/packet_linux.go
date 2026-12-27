package runtime

type packet struct {
	Kind, Session string
	Owner         string   `json:",omitempty"`
	PodUID        string   `json:",omitempty"`
	Op            string   `json:",omitempty"`
	Time          int64    `json:",omitempty"`
	Command       *Command `json:",omitempty"`
	Data          []byte   `json:",omitempty"`
	Exit          int      `json:",omitempty"`
}
