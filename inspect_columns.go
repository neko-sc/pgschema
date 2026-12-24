// Copyright 2026 Neko Works LLC. All rights reserved.
// SPDX-License-Identifier: LicenseRef-Proprietary

package pgschema

import (
	"context"
	"maps"
	"slices"

	"github.com/jackc/pgx/v5"
)

func (i *inspection) inspectColumns(ctx context.Context) error {
	// ALTER COLUMN ... SET stores only n_distinct and n_distinct_inherited; the server keeps a pg_attver of its own next to them.
	rows, err := i.tx.Query(ctx, `SELECT a.attrelid, a.attnum::pg_catalog.int4, a.attname,
			NULLIF(pg_catalog.format_type(a.atttypid, a.atttypmod), '???'),
			collation_namespace.nspname, column_collation.collname, attribute_default.oid,
			CASE WHEN attribute_default.oid IS NULL THEN '' ELSE pg_catalog.pg_get_expr(attribute_default.adbin, attribute_default.adrelid) END,
			CASE a.attgenerated WHEN 's' THEN 'stored' WHEN 'v' THEN 'virtual' END,
			CASE a.attidentity WHEN 'a' THEN 'always' WHEN 'd' THEN 'by default' END,
			sequence_namespace.nspname, sequence_class.relname, sequence.seqstart, sequence.seqincrement, sequence.seqmin, sequence.seqmax,
			sequence.seqcache, sequence.seqcycle, sequence_class.relpersistence = 'u', sequence_class.oid,
			pg_catalog.obj_description(sequence_class.oid, 'pg_class'),
			COALESCE(CASE WHEN a.attstorage <> type.typstorage
				THEN CASE a.attstorage WHEN 'p' THEN 'plain' WHEN 'e' THEN 'external' WHEN 'm' THEN 'main' WHEN 'x' THEN 'extended' END
			END, ''),
			COALESCE(CASE a.attcompression WHEN 'p' THEN 'pglz' WHEN 'l' THEN 'lz4' END, ''),
			a.attstattarget::pg_catalog.int4,
			(SELECT pg_catalog.array_agg(option.value ORDER BY option.position)
				FROM pg_catalog.unnest(a.attoptions) WITH ORDINALITY option(value, position)
				WHERE option.value ~ '^(n_distinct|n_distinct_inherited)='),
			pg_catalog.col_description(a.attrelid, a.attnum)
		FROM pg_catalog.pg_attribute a
		JOIN pg_catalog.pg_type type ON type.oid = a.atttypid
		LEFT JOIN pg_catalog.pg_attrdef attribute_default ON attribute_default.adrelid = a.attrelid AND attribute_default.adnum = a.attnum
		LEFT JOIN pg_catalog.pg_collation column_collation ON column_collation.oid = a.attcollation AND a.attcollation <> type.typcollation
		LEFT JOIN pg_catalog.pg_namespace collation_namespace ON collation_namespace.oid = column_collation.collnamespace
		LEFT JOIN pg_catalog.pg_depend identity ON a.attidentity <> ''
			AND identity.classid = 'pg_catalog.pg_class'::pg_catalog.regclass AND identity.refclassid = 'pg_catalog.pg_class'::pg_catalog.regclass
			AND identity.refobjid = a.attrelid AND identity.refobjsubid = a.attnum AND identity.deptype = 'i'
		LEFT JOIN pg_catalog.pg_class sequence_class ON sequence_class.oid = identity.objid AND sequence_class.relkind = 'S'
		LEFT JOIN pg_catalog.pg_sequence sequence ON sequence.seqrelid = sequence_class.oid
		LEFT JOIN pg_catalog.pg_namespace sequence_namespace ON sequence_namespace.oid = sequence_class.relnamespace
		WHERE a.attrelid = ANY($1::pg_catalog.oid[]) AND a.attnum > 0 AND NOT a.attisdropped
		ORDER BY a.attrelid, a.attnum`, slices.Collect(maps.Keys(i.relations)))
	if err != nil {
		return err
	}

	var (
		relationOID                               uint32
		position                                  int32
		column                                    Column
		collationSchema, collationName            *string
		defaultOID                                *uint32
		expression                                string
		generatedKind                             *GeneratedKind
		identityGeneration                        *IdentityGeneration
		sequenceSchema, sequenceName              *string
		start, increment, minimum, maximum, cache *int64
		cycle, sequenceUnlogged                   *bool
		sequenceOID                               *uint32
		sequenceComment                           *string
	)

	_, err = pgx.ForEachRow(rows, []any{&relationOID, &position, &column.Name, (*rendering)(&column.Type), &collationSchema, &collationName,
		&defaultOID, (*rendering)(&expression), &generatedKind, &identityGeneration, &sequenceSchema, &sequenceName, &start, &increment,
		&minimum, &maximum, &cache, &cycle, &sequenceUnlogged, &sequenceOID, &sequenceComment, &column.Storage, &column.Compression,
		&column.StatisticsTarget, &column.Options, &column.Comment,
	}, func() error {
		if collationName != nil {
			column.Collation = &QualifiedName{Schema: *collationSchema, Name: *collationName}
		}

		if generatedKind != nil {
			column.Generated = &Generated{Kind: *generatedKind, Expression: expression}
		} else {
			column.Default = expression
		}

		if identityGeneration != nil {
			column.Identity = &ColumnIdentity{Generation: *identityGeneration}
			if sequenceName != nil {
				column.Identity.Sequence = &IdentitySequence{
					Schema:    *sequenceSchema,
					Name:      *sequenceName,
					Start:     *start,
					Increment: *increment,
					Minimum:   *minimum,
					Maximum:   *maximum,
					Cache:     *cache,
					Cycle:     *cycle,
					Unlogged:  *sequenceUnlogged,
					ACL:       i.acl(classRelation, *sequenceOID),
					Comment:   sequenceComment,
				}
				// What depends on the sequence, such as a function that calls nextval, depends on its table.
				i.objects[catalogObject{classRelation, *sequenceOID}] = i.objects[catalogObject{classRelation, relationOID}]
			}
		}

		// What depends on a column default depends on its relation.
		if defaultOID != nil {
			i.objects[catalogObject{classAttributeDefault, *defaultOID}] = i.objects[catalogObject{classRelation, relationOID}]
		}

		column.ACL = i.privileges[privilegeTarget{catalogObject{classRelation, relationOID}, position}]
		columns := i.relations[relationOID].columns
		*columns = append(*columns, column)
		column = Column{}
		return nil
	})
	return err
}
