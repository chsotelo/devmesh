// Package web carries the panel's templates and static files inside the binary.
//
//	templates/layouts    the page frame
//	templates/partials   pieces every page shares (navigation, icons)
//	templates/pages      one file per page
//	templates/fragments  the parts of a page that are refreshed on their own
//	templates/dialogs    confirmation and form dialogs
//	static/css           styles: tokens, base, layout, one file per component
//	static/js            behaviour: one module per concern, no inline scripts anywhere
package web

import "embed"

//go:embed templates static
var FS embed.FS
