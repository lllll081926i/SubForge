// SPDX-License-Identifier: GPL-3.0-or-later
package app

// BatchTask 是任务抽屉显示的一行导出任务。
type BatchTask struct {
	Name   string `json:"name"`
	Status string `json:"status"` // 排队中、执行中、已完成、失败、未执行、已取消
	Detail string `json:"detail,omitempty"`
}
