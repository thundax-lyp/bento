SELECT coalesce(jsonb_agg(to_jsonb(w) || jsonb_build_object(
  'destroyed', EXISTS (SELECT 1 FROM workspace_destruction_operation d WHERE d.workspace_id = w.workspace_id),
  'revoked', EXISTS (SELECT 1 FROM bento_member_revocations m WHERE m.member_id = w.member_id),
  'release_operation', c.operation_id
) ORDER BY w.workspace_id), '[]')
FROM default_workspace w
LEFT JOIN LATERAL (
  SELECT operation_id FROM workspace_close_operation c
  WHERE c.workspace_id = w.workspace_id AND c.status = 'succeeded'
    AND c.write_release_confirmed_at IS NOT NULL
    AND (w.member_id, w.allocation_key, w.template, w.instance, w.version, w.volume) =
        (c.member_id, c.allocation_key, c.template, c.instance, c.binding_version, c.volume)
  ORDER BY c.created_at DESC LIMIT 1
) c ON true
WHERE NOT w.archived;
