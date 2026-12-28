package cli

import (
	"strings"
)

type flagOccurrence struct {
	value     string
	isBool    bool
	posBefore int
}

type parsedArgs struct {
	positional []string
	flags      map[string][]flagOccurrence
}

// knownBoolFlags are flags that never consume a following non-flag argument
// unless an explicit '=' value is provided (e.g. --json=false).
var knownBoolFlags = map[string]bool{
	"help":        true,
	"version":     true,
	"json":        true,
	"refresh":     true,
	"create":      true,
	"no-worktree": true,
}

// knownValueFlags are flags that always consume a following non-flag token
// when written without '='. Used during the pre-scan that disambiguates --wait.
var knownValueFlags = map[string]bool{
	"url":          true,
	"remote-url":   true,
	"token":        true,
	"path":         true,
	"title":        true,
	"dest":         true,
	"repo":         true,
	"repos":        true,
	"prompt":       true,
	"blueprint":    true,
	"worktree":     true,
	"branch":       true,
	"provider":     true,
	"model":        true,
	"runtime-mode": true,
	"timeout":      true,
	"status":       true,
	"limit":        true,
	"message":      true,
	"mode":         true,
	"reason":       true,
	"project":      true,
	"type":         true,
	"cron":         true,
	"every-min":    true,
	"time":         true,
	"weekdays":     true,
	"run-at":       true,
	"backend":      true,
	"key":          true,
	"input":        true,
	"value":        true,
	"t3-url":       true,
	"label":        true,
	"role":         true,
}

// isWorkflowsSignal inspects argv to detect whether the invocation targets
// "workflows signal", where --wait takes a string value instead of being a
// boolean flag (as in "dispatch --wait").
func isWorkflowsSignal(argv []string) bool {
	var pos []string
	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--" {
			pos = append(pos, argv[i+1:]...)
			break
		}
		if arg == "-h" {
			continue
		}
		if strings.HasPrefix(arg, "--") {
			if strings.Contains(arg, "=") {
				continue
			}
			key := arg[2:]
			if knownValueFlags[key] && i+1 < len(argv) && !strings.HasPrefix(argv[i+1], "--") && argv[i+1] != "-h" {
				i++
			}
			continue
		}
		pos = append(pos, arg)
	}
	if len(pos) < 2 || pos[0] == "dispatch" {
		return false
	}
	for i := 0; i+1 < len(pos); i++ {
		if pos[i] == "workflows" && pos[i+1] == "signal" {
			return true
		}
	}
	return false
}

// parseArgs parses CLI arguments while accepting flags in ANY position
// (before, between, or after subcommands and positional arguments).
func parseArgs(argv []string) parsedArgs {
	waitTakesValue := isWorkflowsSignal(argv)
	out := parsedArgs{
		positional: make([]string, 0, len(argv)),
		flags:      make(map[string][]flagOccurrence),
	}

	for i := 0; i < len(argv); i++ {
		arg := argv[i]
		if arg == "--" {
			out.positional = append(out.positional, argv[i+1:]...)
			break
		}
		if arg == "-h" {
			out.flags["help"] = append(out.flags["help"], flagOccurrence{
				isBool:    true,
				posBefore: len(out.positional),
			})
			continue
		}
		if arg == "-v" {
			out.flags["version"] = append(out.flags["version"], flagOccurrence{
				isBool:    true,
				posBefore: len(out.positional),
			})
			continue
		}
		if strings.HasPrefix(arg, "--") && len(arg) > 2 {
			body := arg[2:]
			if eqIdx := strings.IndexByte(body, '='); eqIdx != -1 {
				key := body[:eqIdx]
				val := body[eqIdx+1:]
				out.flags[key] = append(out.flags[key], flagOccurrence{
					value:     val,
					isBool:    false,
					posBefore: len(out.positional),
				})
				continue
			}
			key := body
			isBoolFlag := knownBoolFlags[key] || (key == "wait" && !waitTakesValue)
			if isBoolFlag {
				out.flags[key] = append(out.flags[key], flagOccurrence{
					isBool:    true,
					posBefore: len(out.positional),
				})
				continue
			}
			if i+1 < len(argv) {
				next := argv[i+1]
				if !strings.HasPrefix(next, "--") && next != "-h" {
					out.flags[key] = append(out.flags[key], flagOccurrence{
						value:     next,
						isBool:    false,
						posBefore: len(out.positional),
					})
					i++
					continue
				}
			}
			out.flags[key] = append(out.flags[key], flagOccurrence{
				isBool:    true,
				posBefore: len(out.positional),
			})
			continue
		}
		out.positional = append(out.positional, arg)
	}

	return out
}

func (p parsedArgs) strFlag(key string) (string, bool) {
	occs, ok := p.flags[key]
	if !ok || len(occs) == 0 {
		return "", false
	}
	for _, occ := range occs {
		if !occ.isBool {
			return occ.value, true
		}
	}
	return "", false
}

func (p parsedArgs) strFlagOrEmpty(key string) string {
	v, _ := p.strFlag(key)
	return v
}

func (p parsedArgs) boolFlag(key string) bool {
	occs, ok := p.flags[key]
	if !ok || len(occs) == 0 {
		return false
	}
	last := occs[len(occs)-1]
	if last.isBool {
		return true
	}
	return strings.EqualFold(last.value, "true")
}

func (p parsedArgs) strFlagValues(key string) []flagOccurrence {
	occs := p.flags[key]
	var out []flagOccurrence
	for _, occ := range occs {
		if !occ.isBool {
			out = append(out, occ)
		}
	}
	return out
}

// resolveURLs resolves the Factory server base URL and (for "repos clone")
// the optional git remote URL, handling the --url flag cleanly in every position.
func (p parsedArgs) resolveURLs(envURL string) (factoryURL string, cloneRemoteURL string) {
	cmd := ""
	sub := ""
	if len(p.positional) > 0 {
		cmd = p.positional[0]
	}
	if len(p.positional) > 1 {
		sub = p.positional[1]
	}

	urlOccs := p.strFlagValues("url")
	if cmd == "repos" && sub == "clone" {
		if explicitRemote, ok := p.strFlag("remote-url"); ok {
			cloneRemoteURL = explicitRemote
			if len(urlOccs) > 0 {
				factoryURL = urlOccs[0].value
			}
		} else if len(urlOccs) >= 2 {
			factoryURL = urlOccs[0].value
			cloneRemoteURL = urlOccs[len(urlOccs)-1].value
		} else if len(urlOccs) == 1 {
			occ := urlOccs[0]
			_, hasRepo := p.strFlag("repo")
			if occ.posBefore == 0 || hasRepo {
				factoryURL = occ.value
			} else {
				cloneRemoteURL = occ.value
			}
		}
	} else if len(urlOccs) > 0 {
		factoryURL = urlOccs[0].value
	}

	if factoryURL == "" {
		factoryURL = envURL
	}
	if factoryURL == "" {
		factoryURL = defaultFactoryURL
	}
	factoryURL = strings.TrimRight(factoryURL, "/")
	return factoryURL, cloneRemoteURL
}
