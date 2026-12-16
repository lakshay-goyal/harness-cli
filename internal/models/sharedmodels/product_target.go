package sharedmodels

// ProductTarget names what Forge must hand over. It is fixed when the intent is signed.
// Go code writes it; a model never does.
type ProductTarget struct {
	Framework string `yaml:"framework" json:"framework"`                 // one of intakemodels.FrameworkOptions()
	Version   string `yaml:"version,omitempty" json:"version,omitempty"` // pinned version of n8n, crewai, langgraph or the SDK
	Hosting   string `yaml:"hosting,omitempty" json:"hosting,omitempty"` // this_computer | n8n_self_hosted | n8n_cloud
}

// The places a finished product can run.
const (
	HostingThisComputer  = "this_computer"
	HostingN8nSelfHosted = "n8n_self_hosted"
	HostingN8nCloud      = "n8n_cloud"
)
