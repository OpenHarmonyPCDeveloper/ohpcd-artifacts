package jobs

import (
	"context"

	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/catalog"
	"github.com/OpenHarmonyPCDeveloper/ohpcd-artifacts/internal/store"
)

// WheelCounts 是新口径（适配单元）的汇总数字。
type WheelCounts = catalog.WheelsCounts

// WheelCountsFromStore 按库里的文件算新口径的数字。
func WheelCountsFromStore(ctx context.Context, st *store.Store) (WheelCounts, error) {
	doc, err := catalog.BuildWheels(ctx, st)
	if err != nil {
		return WheelCounts{}, err
	}
	return *doc.Counts, nil
}
