package chart

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// standDown is a function for the chart's script. The indentation is that of the script.
const standDown = `# Added by Nanaki. True if a member refuses this pod's password. Near the end of a
# password rotation, the pods that were replaced already do. Such a member may well
# be the master, but this pod cannot find out.
refuses_password() {
    _p=0
    while [ "$_p" -lt "$REPLICA_COUNT" ]; do
        if announce_info "${SERVICE}-announce-${_p}" | grep -qE 'NOAUTH|WRONGPASS'; then
            echo "${SERVICE}-announce-${_p} refuses the password of this pod; standing down."
            return 0
        fi
        _p=$((_p + 1))
    done
    return 1
}

`

// The functions of the script that act on what the other members say about their roles.
var (
	firstRoleCheck = regexp.MustCompile(`(?m)^# True if no member holds the master role\.\nmasterless_now\(\) \{\n`)
	promotion      = regexp.MustCompile(`(?m)^confirm_masterless_and_heal\(\) \{\n`)
	healing        = regexp.MustCompile(`(?m)^heal_stale_sentinel\(\) \{\n`)
)

// PatchSplitBrainScript keeps the chart's script that repairs a set without a master from
// starting a second one. It takes a server that refuses its password for one that is not the
// master. In a pod that still has the old password, it would then promote its own server or
// point the Sentinels at the wrong one, and writes would be lost.
//
// It returns an error if the script does not look as expected.
func PatchSplitBrainScript(script string) (string, error) {
	if strings.Contains(script, "NOAUTH") {
		return "", errors.New("fix-split-brain.sh already deals with refused passwords, so this patch is obsolete")
	}
	for _, change := range []struct {
		place *regexp.Regexp
		apply func(found string) string
	}{
		{firstRoleCheck, func(found string) string { return standDown + found }},
		{promotion, func(found string) string { return found + "    if refuses_password; then return 1; fi\n" }},
		// The caller looks at the variable afterwards.
		{healing, func(found string) string {
			return found + "    ACTUAL_MASTER_INDEX=''\n    if refuses_password; then return 0; fi\n"
		}},
	} {
		if places := change.place.FindAllString(script, -1); len(places) != 1 {
			return "", fmt.Errorf("fix-split-brain.sh has %d places that match %q instead of one", len(places), change.place)
		}
		script = change.place.ReplaceAllStringFunc(script, change.apply)
	}
	return script, nil
}
