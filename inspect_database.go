// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

func (i *inspection) inspectDatabase(ctx context.Context) error {
	database := &i.model.Database
	var oid uint32
	if err := i.tx.QueryRow(ctx, `SELECT d.oid, d.datname, pg_catalog.pg_encoding_to_char(d.encoding),
			CASE d.datlocprovider WHEN 'c' THEN 'libc' WHEN 'i' THEN 'icu' WHEN 'b' THEN 'builtin' END,
			COALESCE(d.datlocale, ''), d.datcollate, d.datctype, COALESCE(d.daticurules, ''), NULLIF(d.datconnlimit, -1), d.datistemplate,
			pg_catalog.pg_get_userbyid(d.datdba), pg_catalog.shobj_description(d.oid, 'pg_database')
		FROM pg_catalog.pg_database d
		WHERE d.datname = pg_catalog.current_database()`).Scan(&oid, &database.Name, &database.Encoding, &database.Locale.Provider,
		&database.Locale.Name, &database.Locale.Collate, &database.Locale.CType, &database.Locale.ICURules, &database.ConnectionLimit,
		&database.Template, &database.Owner, &database.Comment); err != nil {
		return err
	}

	database.ACL = i.acl(classDatabase, oid)

	rows, err := i.tx.Query(ctx, `SELECT COALESCE(r.rolname::pg_catalog.text, ''), setting.entry
		FROM pg_catalog.pg_db_role_setting s
		LEFT JOIN pg_catalog.pg_roles r ON r.oid = s.setrole
		CROSS JOIN LATERAL pg_catalog.unnest(s.setconfig) WITH ORDINALITY setting(entry, position)
		WHERE s.setdatabase = $1
		ORDER BY r.rolname COLLATE "C" NULLS FIRST, setting.position`, oid)
	if err != nil {
		return err
	}

	database.Settings, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (DatabaseSetting, error) {
		var setting DatabaseSetting
		var entry string
		if err := row.Scan(&setting.Role, &entry); err != nil {
			return setting, err
		}

		setting.Name, setting.Value, _ = strings.Cut(entry, "=")
		return setting, nil
	})
	return err
}
