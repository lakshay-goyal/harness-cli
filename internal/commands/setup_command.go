package commands

// setupCommand runs the setup check again without a restart.
func newSetupCommand() Command {
	return Command{
		Name:      "/setup",
		HelpLines: []string{"  /setup             check that everything Forge needs is ready"},
		Run: func(host Host, _ string) Result {
			host.RunSetupCheck()
			return Result{}
		},
	}
}
