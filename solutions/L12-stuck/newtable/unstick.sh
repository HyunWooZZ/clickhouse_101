#!/usr/bin/env bash
set -euo pipefail
quest sql -q "
  CREATE TABLE studio.purchases_new AS studio.purchases;
  INSERT INTO studio.purchases_new (purchase_id, player_id, price, amount)
    SELECT purchase_id, player_id, price, toUInt32(replaceAll(trimBoth(price), ',', ''))
    FROM studio.purchases WHERE player_id != 'p0000042';
  EXCHANGE TABLES studio.purchases AND studio.purchases_new;
  DROP TABLE studio.purchases_new SYNC"
