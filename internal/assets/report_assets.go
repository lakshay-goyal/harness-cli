package assets

import _ "embed"

// ReportPageTemplate is the html/template source of the verification report page.
//
//go:embed report/report.html.tmpl
var ReportPageTemplate string
