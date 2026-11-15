package controlplane

// Screen is what a client shows: TextData, PickerData, FormData,
// PromptData, ConfirmData or InfoData.
type Screen interface{ screen() }

func (TextData) screen()    {}
func (PickerData) screen()  {}
func (FormData) screen()    {}
func (PromptData) screen()  {}
func (ConfirmData) screen() {}
func (InfoData) screen()    {}

// TextData is a plain answer.
type TextData struct {
	Text string `json:"text,omitempty"`
}

// PromptData asks for one value, which the client hands to
// Dispatcher.Answer with Submit; Multiline asks for a text to edit rather
// than a line, and Sensitive for a secret the client neither shows nor keeps.
type PromptData struct {
	Title         string `json:"title,omitempty"`
	Placeholder   string `json:"placeholder,omitempty"`
	Value         string `json:"value,omitempty"`
	Submit        string `json:"submit,omitempty"`
	CancelCommand string `json:"cancel_command,omitempty"`
	Sensitive     bool   `json:"sensitive,omitempty"`
	Multiline     bool   `json:"multiline,omitempty"`
}

type FormData struct {
	Title         string      `json:"title,omitempty"`
	Fields        []FormField `json:"fields,omitempty"`
	SubmitLabel   string      `json:"submit_label,omitempty"`
	CancelLabel   string      `json:"cancel_label,omitempty"`
	SubmitCommand string      `json:"submit_command,omitempty"`
	CancelCommand string      `json:"cancel_command,omitempty"`
	Error         string      `json:"error,omitempty"`
}

type FormField struct {
	ID          string `json:"id,omitempty"`
	Label       string `json:"label,omitempty"`
	Value       string `json:"value,omitempty"`
	EditCommand string `json:"edit_command,omitempty"`
}

type ConfirmData struct {
	Title          string `json:"title,omitempty"`
	Message        string `json:"message,omitempty"`
	ConfirmLabel   string `json:"confirm_label,omitempty"`
	CancelLabel    string `json:"cancel_label,omitempty"`
	ConfirmCommand string `json:"confirm_command,omitempty"`
	CancelCommand  string `json:"cancel_command,omitempty"`
	ConfirmDanger  bool   `json:"confirm_danger,omitempty"`
	CancelDanger   bool   `json:"cancel_danger,omitempty"`
}

type InfoData struct {
	Title        string    `json:"title,omitempty"`
	Text         string    `json:"text,omitempty"`
	Rows         []InfoRow `json:"rows,omitempty"`
	CloseCommand string    `json:"close_command,omitempty"`
}

type InfoRow struct {
	Label string `json:"label,omitempty"`
	Value string `json:"value,omitempty"`
}

func deleteConfirmData(message string, confirmCommand string, cancelCommand string) ConfirmData {
	return ConfirmData{
		Message:        message,
		ConfirmLabel:   "Delete",
		CancelLabel:    "Close",
		ConfirmCommand: confirmCommand,
		CancelCommand:  cancelCommand,
		ConfirmDanger:  true,
	}
}
