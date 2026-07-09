package builtins

import (
	"regexp"
	"strings"

	"github.com/jaylen/karsa/internal/tools"
	"github.com/jaylen/karsa/internal/types"
)

func filePermissionSpec(class tools.PermissionClass, input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	filePath := extractFilePath(input)
	return tools.ToolPermissionSpec{
		Class: class,
		Rule: tools.ToolRuleSpec{
			Content:          filePath,
			SuggestedPattern: generateFilePattern(filePath, workingDir),
			MatchStrategy:    types.MatchGlob,
			Matcher: func(pattern string) bool {
				if filePath == "" {
					return false
				}
				if strings.HasPrefix(pattern, "regex:") {
					matched, err := regexp.MatchString(pattern[6:], filePath)
					return err == nil && matched
				}
				return globMatch(pattern, filePath)
			},
		},
		Paths: []tools.PermissionPathRef{{Path: filePath, Kind: tools.PermissionPathFile}},
	}
}

func imagePermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	imagePath := extractImagePath(input)
	return tools.ToolPermissionSpec{
		Class: tools.PermissionClassReadOnly,
		Rule: tools.ToolRuleSpec{
			Content:          imagePath,
			SuggestedPattern: generateFilePattern(imagePath, workingDir),
			MatchStrategy:    types.MatchGlob,
			Matcher: func(pattern string) bool {
				if imagePath == "" {
					return false
				}
				if strings.HasPrefix(pattern, "regex:") {
					matched, err := regexp.MatchString(pattern[6:], imagePath)
					return err == nil && matched
				}
				return globMatch(pattern, imagePath)
			},
		},
		Paths: []tools.PermissionPathRef{{Path: imagePath, Kind: tools.PermissionPathFile}},
	}
}

func searchPermissionSpec(input map[string]interface{}, workingDir string) tools.ToolPermissionSpec {
	pathValue, _ := input["path"].(string)
	if pathValue == "" {
		pathValue = workingDir
	}
	return tools.ToolPermissionSpec{
		Class: tools.PermissionClassReadOnly,
		Paths: []tools.PermissionPathRef{{Path: pathValue, Kind: tools.PermissionPathSearch}},
	}
}

func shellPermissionSpec(command string) tools.ToolPermissionSpec {
	return tools.ToolPermissionSpec{
		Class:        tools.PermissionClassShell,
		ShellCommand: command,
		Rule: tools.ToolRuleSpec{
			Content:          command,
			SuggestedPattern: generateBashPattern(command),
			MatchStrategy:    types.MatchPrefix,
			Matcher: func(pattern string) bool {
				if command == "" {
					return false
				}
				if strings.HasPrefix(pattern, "regex:") {
					matched, err := regexp.MatchString(pattern[6:], command)
					return err == nil && matched
				}
				return bashPrefixMatch(pattern, command)
			},
		},
	}
}
