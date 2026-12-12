SELECT jsonb_build_object(
  'close', (SELECT count(*) FROM workspace_close_operation WHERE status IN ('accepted', 'pending_confirmation')),
  'reopen', (SELECT count(*) FROM workspace_reopen_operation WHERE status = 'pending_confirmation'),
  'retrieval', (SELECT count(*) FROM workspace_retrieval_operation
    WHERE execution_status IN ('accepted', 'running', 'cleanup_pending') OR cleanup_status = 'pending_confirmation'),
  'initial', (SELECT count(*) FROM default_workspace
    WHERE NOT archived AND (instance IS NULL OR closing) AND NOT released),
  'destroyOnline', (SELECT count(*) FROM workspace_destruction_operation WHERE online_deleted_at IS NULL)
);
