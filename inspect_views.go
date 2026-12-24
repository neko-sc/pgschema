// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

// inspectViews reads views and materialized views. Their dependencies are those of their _RETURN rule.
func (i *inspection) inspectViews(ctx context.Context) error {
	rows, err := i.tx.Query(ctx, `SELECT c.oid, c.reltype, rowtype.typarray, rule.oid, c.relkind = 'm', n.nspname, c.relname,
			pg_catalog.pg_get_viewdef(c.oid), c.reloptions, toast.reloptions, c.relispopulated, COALESCE(am.amname, ''),
			COALESCE((SELECT index_class.relname FROM pg_catalog.pg_index index
				JOIN pg_catalog.pg_class index_class ON index_class.oid = index.indexrelid
				WHERE index.indrelid = c.oid AND index.indisclustered), ''),
			pg_catalog.pg_get_userbyid(c.relowner), pg_catalog.obj_description(c.oid, 'pg_class')
		FROM pg_catalog.pg_class c
		JOIN pg_catalog.pg_namespace n ON n.oid = c.relnamespace
		JOIN pg_catalog.pg_type rowtype ON rowtype.oid = c.reltype
		JOIN pg_catalog.pg_rewrite rule ON rule.ev_class = c.oid AND rule.rulename = '_RETURN'
		LEFT JOIN pg_catalog.pg_am am ON am.oid = c.relam
		LEFT JOIN pg_catalog.pg_class toast ON toast.oid = c.reltoastrelid
		WHERE c.relkind IN ('v', 'm') AND `+userRelation+`
		ORDER BY n.nspname COLLATE "C", c.relname COLLATE "C"`)
	if err != nil {
		return err
	}

	// Each row is scanned into a materialized view; a plain view takes the fields it shares with one.
	var (
		oid, rowType, arrayType, ruleOID uint32
		materialized                     bool
		view                             MaterializedView
		viewOIDs, materializedViewOIDs   []uint32
	)

	i.model.Views, i.model.MaterializedViews = []View{}, []MaterializedView{}
	_, err = pgx.ForEachRow(rows, []any{&oid, &rowType, &arrayType, &ruleOID, &materialized, &view.Schema, &view.Name, (*rendering)(&view.Definition),
		&view.Options, &view.Toast.Options, &view.Populated, &view.AccessMethod, &view.ClusterIndex, &view.Owner, &view.Comment,
	}, func() error {
		// pg_get_viewdef renders the query as a statement, ending in a semicolon.
		view.Definition = strings.TrimSuffix(view.Definition, ";")
		view.Columns = []Column{}
		view.ACL = i.acl(classRelation, oid)
		identity := view.Identity()
		if materialized {
			i.model.MaterializedViews = append(i.model.MaterializedViews, view)
			materializedViewOIDs = append(materializedViewOIDs, oid)
		} else {
			plain := View{
				QualifiedName: view.QualifiedName,
				Definition:    view.Definition,
				Options:       view.Options,
				Columns:       view.Columns,
				Owner:         view.Owner,
				ACL:           view.ACL,
				Comment:       view.Comment,
			}

			identity = plain.Identity()
			i.model.Views = append(i.model.Views, plain)
			viewOIDs = append(viewOIDs, oid)
		}

		i.objects[catalogObject{classRelation, oid}] = identity
		i.objects[catalogObject{classRewrite, ruleOID}] = identity
		i.registerType(rowType, arrayType, identity)
		view = MaterializedView{}
		return nil
	})
	if err != nil {
		return err
	}

	for position, oid := range viewOIDs {
		view := &i.model.Views[position]
		i.relations[oid] = &relation{name: view.QualifiedName, columns: &view.Columns, triggers: &view.Triggers}
	}

	for position, oid := range materializedViewOIDs {
		view := &i.model.MaterializedViews[position]
		i.relations[oid] = &relation{name: view.QualifiedName, columns: &view.Columns, indexes: &view.Indexes}
	}

	return nil
}
