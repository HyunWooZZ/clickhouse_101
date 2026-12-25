-- quest runs this file once, at night, when the shop is quiet.
--
-- The previous owner's note: "Orders that the shop deletes disappear with the
-- next sync, like every other change. This only tidies up."
--
-- TODO(L15-3): how does a sync that asks for changed rows learn of a row that is
-- not there any more?
OPTIMIZE TABLE orders FINAL;
