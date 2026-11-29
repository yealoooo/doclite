package imageops

import "doclite/imaging/imageedit"

// Steps 是这一次保存的处理记录（edit_ops.steps，M22-1，requirements 5.12"处理记录和版本对比"）：ops 和 [Compose] 给的 results
// 一一对应，按 ops 的先后。同一种操作合成一项（位置按第一次，结果按最后一次：左转两次是一项 rotate，转了多少从参数看）；
// 这一页跳过的【手动】操作（批量里不是 current 的页，not_applicable）不记——手画的只用于当前这一页。点了又撤销的不在 ops 里。
// 最多 [MaxOps] 项（ops 的上限）；没有一项时为 nil。
func Steps(ops []Op, results []Result) []imageedit.Step {
	var out []imageedit.Step
	at := map[string]int{}
	for i, op := range ops {
		if i >= len(results) {
			break
		}
		status := results[i].Status
		if op.Manual() && status == StatusNotApplicable {
			continue
		}
		if j, ok := at[op.Type]; ok {
			out[j].Status = status
			continue
		}
		at[op.Type] = len(out)
		out = append(out, imageedit.Step{Type: op.Type, Status: status})
	}
	return out
}
