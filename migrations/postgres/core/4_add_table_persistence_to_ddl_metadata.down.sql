-- Rollback: table metadata without the table's persistence

CREATE OR REPLACE FUNCTION pgstream.get_table_metadata(table_oid oid)
RETURNS jsonb
LANGUAGE SQL
STABLE
SET search_path = pg_catalog,pg_temp
AS $$
    SELECT jsonb_build_object(
        'columns', (
            SELECT jsonb_agg(
                jsonb_build_object(
                    'attnum', a.attnum,
                    'name', a.attname,
                    'type', format_type(a.atttypid, a.atttypmod),
                    'nullable', NOT a.attnotnull,
                    'default', pg_get_expr(d.adbin, d.adrelid),
                    'generated', a.attgenerated != '',
                    'identity', CASE
                        WHEN a.attidentity = 'a' THEN 'ALWAYS'
                        WHEN a.attidentity = 'd' THEN 'BY DEFAULT'
                        ELSE NULL
                    END,
                    'unique', EXISTS(
                        SELECT 1 FROM pg_index i
                        WHERE i.indrelid = table_oid
                        AND i.indisunique
                        AND ARRAY[a.attnum] <@ i.indkey::smallint[]
                    )
                ) ORDER BY a.attnum
            )
            FROM pg_attribute a
            LEFT JOIN pg_attrdef d ON d.adrelid = a.attrelid AND d.adnum = a.attnum
            WHERE a.attrelid = table_oid
            AND a.attnum > 0
            AND NOT a.attisdropped
        ),
        'primary_key_columns', (
            SELECT jsonb_agg(a.attname ORDER BY array_position(i.indkey, a.attnum))
            FROM pg_index i
            JOIN pg_attribute a ON a.attrelid = i.indrelid AND a.attnum = ANY(i.indkey)
            WHERE i.indrelid = table_oid AND i.indisprimary
        )
    );
$$;
