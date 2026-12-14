package commands

// loginCommand opens the masked login box for the OpenRouter key, model and framework.
func newLoginCommand() Command {
	return Command{
		Name:      "/login",
		HelpLines: []string{"  /login             save your OpenRouter API key for this project"},
		Run: func(host Host, _ string) Result {
			host.OpenLogin()
			return Result{}
		},
	}
}
