// SPDX-License-Identifier: GPL-3.0-only

// Package homebrew holds the reviewable owned-tap formula template. The
// rendered file is placed in glenngillen/homebrew-tap as Formula/tf.rb.
package homebrew

import _ "embed"

// FormulaTemplate is the text/template source for Formula/tf.rb.
//
//go:embed tf.rb.tmpl
var FormulaTemplate string
