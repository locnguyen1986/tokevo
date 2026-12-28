package config

import (
	"errors"
	"regexp"
	"strings"
)

const DefaultCLICommand = "tokevo"

var (
	cliCommandPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,22}[a-z0-9]$`)
	takenCommands     = wordSet(`
		alias bash bg break builtin case cat cd chmod chown cmd command continue coproc cp curl declare dir disown
		do docker done echo elif else enable esac eval exec exit export false fg fi for function gh git hash help
		history if in jobs kill let local logout ls mkdir mv node npm npx popd powershell printf ps pushd pwd pwsh
		python python3 read readonly return rm select set sh shift source ssh sudo test then time times trap true
		type typeset ulimit umask unalias unset until wait wget where which while zsh
		claude codex copilot droid jan omp opencode pi`)
)

func wordSet(words string) map[string]bool {
	set := map[string]bool{}
	for _, word := range strings.Fields(words) {
		set[word] = true
	}
	return set
}

func ParseCLICommand(value string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(value))
	switch {
	case name == "" || name == DefaultCLICommand:
		return "", nil
	case !cliCommandPattern.MatchString(name):
		return "", errors.New("a command name has 2 to 24 letters, digits or dashes, and starts with a letter")
	case strings.HasPrefix(name, DefaultCLICommand+"-"):
		return "", errors.New("names that start with tokevo- are used by Tokevo itself")
	case takenCommands[name]:
		return "", errors.New(name + " is already the name of another command")
	}
	return name, nil
}
