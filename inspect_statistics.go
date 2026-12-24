// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func (i *inspection) inspectStatistics(ctx context.Context) error {
	rows, err := i.tx.Query(ctx, `SELECT s.oid, n.nspname, s.stxname, table_namespace.nspname, c.relname, pg_catalog.pg_get_statisticsobjdef(s.oid),
			s.stxstattarget::pg_catalog.int4, pg_catalog.pg_get_userbyid(s.stxowner), pg_catalog.obj_description(s.oid, 'pg_statistic_ext')
		FROM pg_catalog.pg_statistic_ext s
		JOIN pg_catalog.pg_namespace n ON n.oid = s.stxnamespace
		JOIN pg_catalog.pg_class c ON c.oid = s.stxrelid
		JOIN pg_catalog.pg_namespace table_namespace ON table_namespace.oid = c.relnamespace
		WHERE `+userSchema+` AND `+notExtensionMember("pg_catalog.pg_statistic_ext", "s.oid")+`
		ORDER BY n.nspname COLLATE "C", s.stxname COLLATE "C"`)
	if err != nil {
		return err
	}

	i.model.Statistics, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (Statistics, error) {
		var oid uint32
		var statistics Statistics
		if err := row.Scan(&oid, &statistics.Schema, &statistics.Name, &statistics.Table.Schema, &statistics.Table.Name,
			(*rendering)(&statistics.Definition), &statistics.StatisticsTarget, &statistics.Owner, &statistics.Comment); err != nil {
			return statistics, err
		}

		i.objects[catalogObject{classStatistics, oid}] = statistics.Identity()
		return statistics, nil
	})
	return err
}
