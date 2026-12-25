SELECT slot, platform, sum(purchases), sum(revenue), sum(buyers)
FROM revenue
GROUP BY slot, platform
