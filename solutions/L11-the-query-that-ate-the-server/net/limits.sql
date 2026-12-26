CREATE SETTINGS PROFILE analysts SETTINGS
    max_concurrent_queries_for_user = 2 READONLY,
    max_memory_usage = 500000000 READONLY,
    max_memory_usage_for_user = 1000000000 READONLY
TO analyst;
