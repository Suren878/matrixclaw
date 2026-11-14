package controlplane

import (
	"context"
	"fmt"
	"strings"

	"github.com/Suren878/matrixclaw/internal/core"
	"github.com/Suren878/matrixclaw/internal/setup"
	"github.com/Suren878/matrixclaw/internal/textutil"
)

// /prompts sends a connected MCP server's prompt as the user's message.
var (
	promptsRoot  = verb(CommandPrompts, "", 0)
	promptsOpen  = verb(CommandPrompts, "open", 2)
	promptsForm  = verb(CommandPrompts, "form", 1)
	promptsField = verb(CommandPrompts, "field", 2)
	promptsSet   = valueVerb(CommandPrompts, "set", 2)
	promptsSend  = verb(CommandPrompts, "send", 1)
)

// promptForm is a prompt's arguments being filled, kept in the form store.
type promptForm struct {
	prompt setup.MCPPrompt
	values map[string]string
}

func (d *Dispatcher) handlePrompts(ctx context.Context, r Route) (Result, error) {
	switch r.Verb {
	case promptsOpen:
		return d.openPrompt(ctx, r.arg(0), r.arg(1))
	case promptsForm:
		return d.promptFormScreen(r.arg(0))
	case promptsField:
		return d.promptFieldPrompt(r.arg(0), r.arg(1))
	case promptsSet:
		return d.setPromptArgument(r.arg(0), r.arg(1), r.Value)
	case promptsSend:
		return d.sendPromptForm(ctx, r.arg(0))
	default:
		return d.promptsPicker(ctx)
	}
}

func (d *Dispatcher) promptsPicker(ctx context.Context) (Result, error) {
	prompts, err := d.daemon.MCPPrompts(ctx)
	if err != nil {
		return Result{}, err
	}
	picker := NewPickerData(PickerMCPPrompts, "MCP Prompts").Command(promptsRoot.command())
	for _, prompt := range prompts {
		picker.Item(PickerItem{
			ID:      prompt.Server + "/" + prompt.Name,
			Title:   prompt.Server + ": " + textutil.FirstNonEmpty(prompt.Title, prompt.Name),
			Info:    prompt.Description,
			Command: promptsOpen.command(prompt.Server, prompt.Name),
		})
	}
	if len(prompts) == 0 {
		picker.Static("empty", "No MCP prompts", "No connected MCP server offers prompts.")
	}
	return Result{Screen: picker.Build()}, nil
}

// openPrompt sends a prompt without arguments at once and opens the form of
// one with arguments.
func (d *Dispatcher) openPrompt(ctx context.Context, server, name string) (Result, error) {
	prompts, err := d.daemon.MCPPrompts(ctx)
	if err != nil {
		return Result{}, err
	}
	for _, prompt := range prompts {
		if prompt.Server != server || prompt.Name != name {
			continue
		}
		if len(prompt.Arguments) == 0 {
			return d.sendPrompt(ctx, prompt, nil)
		}
		return d.promptFormScreen(d.forms.open(promptForm{prompt: prompt, values: map[string]string{}}))
	}
	return textResult("MCP prompt not found: " + server + " " + name), nil
}

func (d *Dispatcher) promptFormScreen(formID string) (Result, error) {
	form, ok := formValue[promptForm](d.forms, formID)
	if !ok {
		return textResult("This prompt form has expired. Open the prompt again."), nil
	}
	fields := make([]FormField, 0, len(form.prompt.Arguments))
	for _, arg := range form.prompt.Arguments {
		label := arg.Name
		if arg.Required {
			label += " *"
		}
		fields = append(fields, FormField{ID: arg.Name, Label: label, Value: form.values[arg.Name], EditCommand: promptsField.command(formID, arg.Name)})
	}
	return Result{Screen: FormData{
		Title:         form.prompt.Server + ": " + textutil.FirstNonEmpty(form.prompt.Title, form.prompt.Name),
		Fields:        fields,
		SubmitLabel:   "Send",
		CancelLabel:   "Close",
		SubmitCommand: promptsSend.command(formID),
		CancelCommand: promptsRoot.command(),
	}}, nil
}

func (d *Dispatcher) promptFieldPrompt(formID, name string) (Result, error) {
	form, ok := formValue[promptForm](d.forms, formID)
	if !ok {
		return textResult("This prompt form has expired. Open the prompt again."), nil
	}
	for _, arg := range form.prompt.Arguments {
		if arg.Name == name {
			return Result{Screen: PromptData{
				Title:         strings.Join(textutil.NonBlank(arg.Name, arg.Description), ": "),
				Value:         form.values[name],
				Submit:        promptsSet.command(formID, name),
				CancelCommand: promptsForm.command(formID),
				Multiline:     true,
			}}, nil
		}
	}
	return d.promptFormScreen(formID)
}

func (d *Dispatcher) setPromptArgument(formID, name, value string) (Result, error) {
	form, ok := formValue[promptForm](d.forms, formID)
	if !ok {
		return textResult("This prompt form has expired. Open the prompt again."), nil
	}
	form.values[name] = value
	d.forms.put(formID, form)
	return d.promptFormScreen(formID)
}

func (d *Dispatcher) sendPromptForm(ctx context.Context, formID string) (Result, error) {
	form, ok := formValue[promptForm](d.forms, formID)
	if !ok {
		return textResult("This prompt form has expired. Open the prompt again."), nil
	}
	for _, arg := range form.prompt.Arguments {
		if arg.Required && strings.TrimSpace(form.values[arg.Name]) == "" {
			screen, err := d.promptFormScreen(formID)
			if data, isForm := screen.Screen.(FormData); isForm {
				data.Error = arg.Name + " is required."
				screen.Screen = data
			}
			return screen, err
		}
	}
	result, err := d.sendPrompt(ctx, form.prompt, form.values)
	if err == nil {
		d.forms.close(formID)
	}
	return result, err
}

// sendPrompt renders the prompt and sends it to the current session as the
// user's message.
func (d *Dispatcher) sendPrompt(ctx context.Context, prompt setup.MCPPrompt, values map[string]string) (Result, error) {
	sessionID, session, err := d.currentSession(ctx)
	if err != nil {
		return Result{}, err
	}
	if sessionID == "" {
		return textResult("Select or create a session first."), nil
	}
	if session != nil && !d.mayUse(*session) {
		return textResult(unattendedRefusal), nil
	}
	text, err := d.daemon.RenderMCPPrompt(ctx, prompt.Server, prompt.Name, values)
	if err != nil {
		return textResult(err.Error()), nil
	}
	if strings.TrimSpace(text) == "" {
		return textResult("The prompt rendered no text."), nil
	}
	if _, err := d.daemon.Send(ctx, core.HandleMessageInput{SessionID: sessionID, WorkingDir: d.workingDir, Text: text}); err != nil {
		return Result{}, err
	}
	return Result{Screen: TextData{Text: fmt.Sprintf("Sent the prompt %s: %s.", prompt.Server, textutil.FirstNonEmpty(prompt.Title, prompt.Name))}, ReloadSnapshot: true}, nil
}
