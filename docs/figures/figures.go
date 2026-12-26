package figures

// All draws every picture, in the guides' order.
func All() []*Fig {
	return []*Fig{
		l1Columns(),
		l2Parts(), l2OK(), l2Retry(),
		l3Granules(), l3KeyOrder(),
		l4Version(), l4Partitions(),
		l5Trigger(), l5States(), l5Repeat(),
		l6OnCluster(), l6Quorum(),
		l7Shards(), l7Subquery(), l7Queue(),
		l8Note(), l8Ready(), l8NewShard(),
		l9For(), l9Silence(),
		l10Snapshot(), l10FullDisk(),
		l11Overcommit(),
		l12Line(), l12Forgotten(),
		l13Obeys(), l13Chain(),
		l14View(), l14Rotate(),
		l15LateCommit(), l15Deleted(),
		l16Tables(), l16AtLeastOnce(),
		l17Ready(),
	}
}
