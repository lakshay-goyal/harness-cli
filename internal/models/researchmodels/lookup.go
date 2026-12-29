package researchmodels

// The places a question may be answered, nearest place first (S10 step 1).
const (
	LookupPlaceBlocks        = "blocks"
	LookupPlaceFrameworkPage = "framework_page"
	LookupPlaceCache         = "cache"
	LookupPlaceOfficialPage  = "official_page"
	LookupPlaceWebSearch     = "web_search"
	// LookupPlacePerson marks an answer the person typed when research could not find it.
	LookupPlacePerson = "person"
)

// Research question and answer limits (S04 step 2, S10 steps 1 and 5).
const (
	MaxResearchQuestions     = 5
	DefaultLookupMaxWebCalls = 3
	MaxResearchAnswerWords   = 40
)

// The statuses of one research answer (S10 step 5).
const (
	ResearchAnswerAnswered = "answered"
	ResearchAnswerUnknown  = "unknown"
)

// LookupPlan says where one question may be answered, nearest place first.
type LookupPlan struct {
	QuestionID   string   `json:"question_id"`
	Question     string   `json:"question,omitempty"`
	Decides      string   `json:"decides,omitempty"`
	Places       []string `json:"places"`                  // blocks | framework_page | cache | official_page | web_search
	OfficialURLs []string `json:"official_urls,omitempty"` // from the framework page or block
	MaxWebCalls  int      `json:"max_web_calls"`           // default 3
}

// ResearchQuestion is one question of S04 step 2 that research must answer or mark unknown.
type ResearchQuestion struct {
	ID         string `json:"id"`
	Framework  string `json:"framework,omitempty"`
	Text       string `json:"text"`
	Decides    string `json:"decides,omitempty"`
	MustHave   bool   `json:"must_have,omitempty"`
	AnsweredBy string `json:"answered_by,omitempty"`
	// Options are up to 4 likely answers the person can pick when the question is asked to them.
	Options []string `json:"options,omitempty"`
}

// ResearchAnswer is the answer JSON shape of S10 step 5. Go fills Quote from the saved page.
type ResearchAnswer struct {
	QuestionID string `json:"question_id"`
	Question   string `json:"question,omitempty"`
	Framework  string `json:"framework,omitempty"`
	Status     string `json:"status"` // answered | unknown
	Answer     string `json:"answer"`
	Paragraph  int    `json:"paragraph,omitempty"`
	URL        string `json:"url,omitempty"`
	Decides    string `json:"decides,omitempty"`
	Place      string `json:"place,omitempty"`
	Quote      string `json:"quote,omitempty"`
	// Retrieved is the day the answer was found (YYYY-MM-DD); its page can be an older copy from the page cache. For an
	// answer of the shared research cache it is the day of that entry. FrameworkVersion is the version of the framework
	// the question was asked for. Both are empty in files of an older Forge and for an answer that came from no web page.
	Retrieved        string `json:"retrieved,omitempty"`
	FrameworkVersion string `json:"framework_version,omitempty"`
}

// LookupBlock is one tested block fact Go may answer a question from (place 1).
type LookupBlock struct {
	Name     string   `json:"name"`
	Says     string   `json:"says"`
	Settings []string `json:"settings,omitempty"`
	Defaults string   `json:"defaults,omitempty"`
}
