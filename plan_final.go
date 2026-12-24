// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// final renders the database's owner, comment, ACL, connection limit, template flag and settings. They run last,
// because an ACL, a connection limit or settings such as default_transaction_read_only would break the plan's own
// connections.
func (m *Model) final(databaseName string, options PlanOptions) []string {
	database := pgx.Identifier{databaseName}.Sanitize()
	statements := []string{}
	if !options.NoOwners {
		statements = append(statements, alterOwner("DATABASE", database, m.Database.Owner))
	}

	if m.Database.Comment != nil {
		statements = append(statements, fmt.Sprintf("COMMENT ON DATABASE %s IS %s", database, quoteLiteral(*m.Database.Comment)))
	}

	if !options.NoPrivileges && m.Database.ACL != nil {
		statements = append(statements, aclStatements("", "DATABASE "+database, options.aclOwner(m.Database.Owner), m.Database.ACL)...)
	}

	if m.Database.ConnectionLimit != nil {
		statements = append(statements, fmt.Sprintf("ALTER DATABASE %s CONNECTION LIMIT = %d", database, *m.Database.ConnectionLimit))
	}

	if m.Database.Template {
		statements = append(statements, fmt.Sprintf("ALTER DATABASE %s IS_TEMPLATE = true", database))
	}

	for _, setting := range m.Database.Settings {
		target := "DATABASE " + database
		if setting.Role != "" {
			target = "ROLE " + pgx.Identifier{setting.Role}.Sanitize() + " IN DATABASE " + database
		}

		statements = append(statements, fmt.Sprintf("ALTER %s SET %s TO %s", target, pgx.Identifier{setting.Name}.Sanitize(), settingValue(setting.Name, setting.Value)))
	}

	return statements
}

// listSettings are the parameters whose value is a list of names. The server quotes each element of a list given as
// separate string constants, so the value is passed element by element, as pg_dump does.
var listSettings = []string{"local_preload_libraries", "search_path", "session_preload_libraries", "shared_preload_libraries", "temp_tablespaces",
	"unix_socket_directories"}

func settingValue(name, value string) string {
	if !slices.Contains(listSettings, strings.ToLower(name)) {
		return quoteLiteral(value)
	}

	var (
		elements []string
		element  strings.Builder
		quoted   bool
	)

	for position := 0; position < len(value); position++ {
		character := value[position]
		switch {
		case quoted && character == '"' && position+1 < len(value) && value[position+1] == '"':
			element.WriteByte('"')
			position++
		case character == '"':
			quoted = !quoted
		case quoted:
			element.WriteByte(character)
		case character == ',':
			elements = append(elements, quoteLiteral(element.String()))
			element.Reset()
		case character != ' ' && character != '\t' && character != '\n' && character != '\r':
			element.WriteByte(character)
		}
	}

	return strings.Join(append(elements, quoteLiteral(element.String())), ", ")
}
