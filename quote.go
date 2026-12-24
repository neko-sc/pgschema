// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import "strings"

// Identifiers are quoted with pgx.Identifier.Sanitize, which always quotes, so generated DDL never depends on the keyword list of a server version.

// quoteLiteral renders a string constant for a session with standard_conforming_strings on.
func quoteLiteral(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}
