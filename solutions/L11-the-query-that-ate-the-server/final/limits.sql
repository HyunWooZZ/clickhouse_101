-- At most two reports at a time, and the others wait in a queue. Each may take
-- 500 MB, about twice what a report needs. At worst that is 1 GB for all
-- analysts, and the other half stays for the loader (460 MB), the dashboard, and
-- the server itself. READONLY: nobody may change that.
CREATE RESOURCE query (QUERY);
CREATE WORKLOAD all;
CREATE WORKLOAD analysts IN all SETTINGS max_concurrent_queries = 2;
CREATE SETTINGS PROFILE analysts SETTINGS
    workload = 'analysts' READONLY,
    max_memory_usage = 500000000 READONLY
TO analyst;
