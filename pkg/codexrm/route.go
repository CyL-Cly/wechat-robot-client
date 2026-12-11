package codexrm

import "strings"

type Command struct {
	Name    string
	Help    string
	Kind    string
	Enabled bool
	MinArgs int
	MaxArgs int
}

type Input struct {
	ChatRoom      bool
	Self          bool
	GlobalEnabled bool
	Enrolled      bool
	Mode          string
	Text          string
	Commands      []Command
	Grants        map[string]bool
}

type Outcome struct {
	Consume bool
	Op      string
	Reply   string
	Name    string
	Args    []string
	Mode    string
}

func IsSlashCommand(text string) bool {
	return strings.HasPrefix(strings.TrimSpace(text), "/")
}

func Decide(in Input) Outcome {
	if in.Self || in.ChatRoom || !in.GlobalEnabled || !in.Enrolled {
		return Outcome{}
	}
	mode := in.Mode
	if mode != "tools" && mode != "admin" {
		mode = "text"
	}
	if IsSlashCommand(in.Text) {
		return decideCommand(in, strings.TrimSpace(in.Text), mode)
	}
	return Outcome{Consume: true, Op: "codex", Mode: mode}
}

func decideCommand(in Input, text, mode string) Outcome {
	name, args := splitCommand(text)
	switch name {
	case "help":
		return Outcome{Consume: true, Op: "reply", Reply: helpText(in), Mode: mode}
	case "new":
		return Outcome{Consume: true, Op: "new", Mode: mode}
	case "status":
		return Outcome{Consume: true, Op: "status", Mode: mode}
	case "stop":
		return Outcome{Consume: true, Op: "stop", Mode: mode}
	}
	command, ok := findCommand(in.Commands, name)
	if !ok {
		return Outcome{Consume: true, Op: "reply", Reply: "未知命令，发送 /help 查看可用命令。", Mode: mode}
	}
	if !command.Enabled {
		return Outcome{Consume: true, Op: "reply", Reply: "命令已停用", Name: name, Mode: mode}
	}
	if in.Grants == nil || !in.Grants[name] {
		return Outcome{Consume: true, Op: "reply", Reply: "无权调用该命令", Name: name, Mode: mode}
	}
	if len(args) < command.MinArgs || (command.MaxArgs >= 0 && len(args) > command.MaxArgs) {
		return Outcome{Consume: true, Op: "reply", Reply: "参数错误", Name: name, Mode: mode}
	}
	for _, arg := range args {
		if len(arg) > 200 || strings.ContainsAny(arg, "\r\n") {
			return Outcome{Consume: true, Op: "reply", Reply: "参数错误", Name: name, Mode: mode}
		}
	}
	op := "web"
	if command.Kind == "local" {
		op = "local"
	}
	return Outcome{Consume: true, Op: op, Name: name, Args: args, Mode: mode}
}

func splitCommand(text string) (string, []string) {
	fields := strings.Fields(strings.TrimPrefix(text, "/"))
	if len(fields) == 0 {
		return "", nil
	}
	return fields[0], fields[1:]
}

func findCommand(commands []Command, name string) (Command, bool) {
	for _, command := range commands {
		if command.Name == name {
			return command, true
		}
	}
	return Command{}, false
}

func helpText(in Input) string {
	lines := []string{"/help 查看命令", "/new 开始新的 Codex 会话", "/status 查看自己的任务", "/stop 停止自己的任务"}
	for _, command := range in.Commands {
		if !command.Enabled || in.Grants == nil || !in.Grants[command.Name] {
			continue
		}
		help := command.Help
		if help == "" {
			help = command.Kind
		}
		lines = append(lines, "/"+command.Name+" "+help)
	}
	return strings.Join(lines, "\n")
}

// Segments splits a reply at blank lines before applying the message length limit.
func Segments(text string, limit int) []string {
	if limit <= 0 {
		limit = 1500
	}
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	var out []string
	start := 0
	for end := 0; end <= len(lines); end++ {
		if end < len(lines) && strings.TrimSpace(lines[end]) != "" {
			continue
		}
		if start < end {
			runes := []rune(strings.Join(lines[start:end], "\n"))
			for len(runes) > limit {
				out = append(out, string(runes[:limit]))
				runes = runes[limit:]
			}
			out = append(out, string(runes))
		}
		start = end + 1
	}
	if len(out) == 0 {
		return []string{"（无文本结果）"}
	}
	return out
}
