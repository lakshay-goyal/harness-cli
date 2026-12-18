package commands

import (
	"strconv"
	"strings"
)

// difficultyHost is the optional screen capability /difficulty uses. The session screen implements it.
type difficultyHost interface {
	SetDifficulty(number int) error
	CurrentDifficulty() int
}

// newDifficultyCommand shows or changes the request's difficulty number from 1 to 5. Go reads the number; no model sets it.
func newDifficultyCommand() Command {
	return Command{
		Name:      "/difficulty",
		HelpLines: []string{"  /difficulty [1-5]  show or change the difficulty number; thinking follows it (Go only, no model)"},
		Run: func(host Host, arguments string) Result {
			setter, ok := host.(difficultyHost)
			if !ok {
				host.PrintError("Difficulty is not available in this session")
				return Result{}
			}
			text := strings.TrimSpace(arguments)
			if text == "" {
				host.PrintNotice("Difficulty: " + strconv.Itoa(setter.CurrentDifficulty()) + " of 5")
				return Result{}
			}
			number, err := strconv.Atoi(text)
			if err != nil || number < 1 || number > 5 {
				host.PrintError("Difficulty must be a number from 1 to 5")
				return Result{}
			}
			if err := setter.SetDifficulty(number); err != nil {
				host.PrintError(err.Error())
				return Result{}
			}
			host.PrintNotice("Difficulty set to " + strconv.Itoa(number) + " of 5")
			return Result{}
		},
	}
}
