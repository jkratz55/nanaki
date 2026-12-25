package gitops

import (
	"fmt"
	"strings"

	"github.com/jkratz55/nanaki/internal/portal/db/dbgen"
	"github.com/jkratz55/nanaki/internal/portal/instances"
)

// description is what people read about a change request in Git and on the Git host
// (SPEC §10.3).
type description struct {
	change    dbgen.ChangeRequest
	instance  dbgen.Instance
	requester string // e-mail address; may be empty
	portalURL string
}

// title is the subject of the commit and the title of the pull request.
func (d description) title() string {
	spec := d.change.SpecAfter
	if spec == nil {
		spec = d.change.SpecBefore
	}
	return fmt.Sprintf("nanaki: %s %s %s in %s", d.change.Type, d.instance.Engine, d.instance.Name, spec.Environment)
}

// commitMessage says in its trailers what the commit belongs to.
func (d description) commitMessage() string {
	message := fmt.Sprintf("%s\n\nChange-Id: %s\nInstance-Id: %s\n", d.title(), d.change.ID, d.instance.ID)
	if d.requester != "" {
		message += "Requested-By: " + d.requester + "\n"
	}
	return message
}

// pullRequest is the description of the pull request, in Markdown.
func (d description) pullRequest() string {
	var text strings.Builder
	fmt.Fprintf(&text, "[Change request in Nanaki](%s/changes/%s)", d.portalURL, d.change.ID)
	if d.requester != "" {
		fmt.Fprintf(&text, ", requested by %s", inline(d.requester))
	}
	text.WriteString("\n\n")
	if d.change.Reason != "" {
		fmt.Fprintf(&text, "Reason: %s\n\n", inline(d.change.Reason))
	}
	if d.change.Type == instances.TypeDelete {
		text.WriteString("**This deletes the instance and all of its data.**\n")
		return text.String()
	}
	d.writeDifferences(&text)
	if consequences := instances.ConsequencesOf(d.change); len(consequences) > 0 {
		text.WriteString("\nWhat this means:\n\n")
		for _, consequence := range consequences {
			fmt.Fprintf(&text, "- %s\n", inline(consequence.Message))
		}
	}
	return text.String()
}

func (d description) writeDifferences(text *strings.Builder) {
	differences := instances.Compare(d.change.SpecBefore, d.change.SpecAfter)
	if len(differences) == 0 {
		text.WriteString("The specification stays the same. The file is written anew, with the current settings of the environment.\n")
		return
	}
	text.WriteString("| Field | From | To |\n| --- | --- | --- |\n")
	for _, difference := range differences {
		fmt.Fprintf(text, "| %s | %s | %s |\n", inline(difference.Field), cell(difference.From), cell(difference.To))
	}
}

func cell(value any) string {
	if value == nil {
		return ""
	}
	return inline(fmt.Sprint(value))
}

// markdown are the characters that could make text something else than text.
var markdown = strings.NewReplacer(
	`\`, `\\`, "|", `\|`, "`", "\\`", "*", `\*`, "_", `\_`, "[", `\[`, "]", `\]`, "<", `\<`, ">", `\>`, "#", `\#`, "!", `\!`, "@", `\@`,
)

// inline returns text that Markdown shows as it is, on one line.
func inline(text string) string {
	return markdown.Replace(strings.Join(strings.Fields(text), " "))
}
