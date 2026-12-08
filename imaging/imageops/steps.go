package imageops

import "doclite/imaging/imageedit"

// Steps 是这一次保存的处理记录（edit_ops.steps，M22-1，requirements 5.12"处理记录和版本对比"）：ops 和 [Compose] 给的 results
// 一一对应，按 ops 的先后。同一种操作合成一项（位置按第一次，结果按最后一次：左转两次是一项 rotate，转了多少从参数看）；
// 这一页跳过的【手动】操作（批量里不是 current 的页，not_applicable）不记——手画的只用于当前这一页。点了又撤销的不在 ops 里。
// 自动摆正、自动纠斜 nothing 且没有测出值（Value 为空）时记 Undetected（测不出，M22-5），同样按最后一次。
// 最多 [MaxOps] 项（ops 的上限）；没有一项时为 nil。
func Steps(ops []Op, results []Result) []imageedit.Step {
	var out []imageedit.Step
	at := map[string]int{}
	for i, op := range ops {
		if i >= len(results) {
			break
		}
		r := results[i]
		if op.Manual() && r.Status == StatusNotApplicable {
			continue
		}
		step := imageedit.Step{Type: op.Type, Status: r.Status,
			Undetected: (op.Type == TypeOrient || op.Type == TypeDeskew) && r.Status == StatusNothing && r.Value == nil}
		if j, ok := at[op.Type]; ok {
			out[j] = step
			continue
		}
		at[op.Type] = len(out)
		out = append(out, step)
	}
	return out
}
