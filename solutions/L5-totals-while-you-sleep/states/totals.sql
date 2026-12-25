SELECT slot, platform, sum(purchases), sum(revenue), uniqExactMerge(buyers)
FROM revenue
GROUP BY slot, platform
