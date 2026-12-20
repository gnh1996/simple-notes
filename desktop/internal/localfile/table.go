package localfile

import "strings"

// preserveUnchangedTables 把 next 中「单元格内容未变化」的表格恢复成 original 的原始排版。
//
// Vditor IR 的 getValue() 会把整篇 DOM 交给 Lute 的 FormatRenderer 序列化，
// 表格因此被重排（补空格、规范分隔线、改转义）。这里按表格顺序与单元格内容比对：
// 只有真正改动过单元格的表格保留编辑器输出，其余表格写回磁盘原文。
// 对齐方式（:---:）不参与比对：格式化造成的分隔线变化不应算作内容修改。
func preserveUnchangedTables(original, next string) string {
	original = normalizeNewlines(original)
	next = normalizeNewlines(next)
	if original == next {
		return next
	}

	originalLines := strings.Split(original, "\n")
	nextLines := strings.Split(next, "\n")
	originalTables := parseMarkdownTables(originalLines)
	nextTables := parseMarkdownTables(nextLines)
	if len(originalTables) == 0 || len(nextTables) == 0 {
		return next
	}

	used := make([]bool, len(originalTables))
	replacements := make(map[int][]string, len(nextTables))
	spans := make(map[int]tableSpan, len(nextTables))
	for _, span := range nextTables {
		spans[span.start] = span
		for index, originalSpan := range originalTables {
			if used[index] || !tablesEquivalent(originalSpan.cells, span.cells) {
				continue
			}
			used[index] = true
			replacements[span.start] = append([]string(nil), originalLines[originalSpan.start:originalSpan.end]...)
			break
		}
	}
	if len(replacements) == 0 {
		return next
	}

	out := make([]string, 0, len(nextLines))
	for i := 0; i < len(nextLines); {
		if span, ok := spans[i]; ok {
			if replacement, ok := replacements[i]; ok {
				out = append(out, replacement...)
			} else {
				out = append(out, nextLines[span.start:span.end]...)
			}
			i = span.end
			continue
		}
		out = append(out, nextLines[i])
		i++
	}
	return strings.Join(out, "\n")
}

type tableSpan struct {
	start int // 起始行（含）
	end   int // 结束行（不含）
	cells [][]string
}

// parseMarkdownTables 识别 GFM 表格块：表头 + 分隔行 + 连续含 `|` 的正文行。
// 围栏 / 缩进代码块与 Setext 标题（标题 + 单独 ---）不是表格，不参与识别。
func parseMarkdownTables(lines []string) []tableSpan {
	tables := make([]tableSpan, 0, 2)
	var fenceChar byte
	fenceLen := 0
	for i := 0; i+1 < len(lines); i++ {
		line := lines[i]
		if fenceLen > 0 {
			if isClosingFence(line, fenceChar, fenceLen) {
				fenceLen = 0
			}
			continue
		}
		if ch, n, ok := openingFence(line); ok {
			fenceChar, fenceLen = ch, n
			continue
		}
		if isIndentedCodeLine(line) || isIndentedCodeLine(lines[i+1]) {
			continue
		}
		// 没有管道的单行 + --- 是 Setext 标题，不是表格。
		if !strings.Contains(line, "|") || !strings.Contains(lines[i+1], "|") {
			continue
		}
		header := splitTableRow(line)
		separator := splitTableRow(lines[i+1])
		if len(header) == 0 || len(separator) == 0 || len(header) != len(separator) || !allSeparatorCells(separator) {
			continue
		}
		rows := make([][]string, 0, 4)
		rows = append(rows, normalizeCells(header))
		end := i + 2
		for end < len(lines) {
			rowLine := lines[end]
			if isIndentedCodeLine(rowLine) || strings.TrimSpace(rowLine) == "" || !strings.Contains(rowLine, "|") {
				break
			}
			rows = append(rows, normalizeCells(splitTableRow(rowLine)))
			end++
		}
		tables = append(tables, tableSpan{start: i, end: end, cells: rows})
		i = end - 1
	}
	return tables
}

// openingFence 识别围栏代码块起始行（最多 3 个前导空格 + 至少 3 个 ` 或 ~）。
// 反引号围栏的 info string 不允许再含反引号（CommonMark）。
func openingFence(line string) (byte, int, bool) {
	index := 0
	for index < len(line) && line[index] == ' ' && index < 4 {
		index++
	}
	if index > 3 || index >= len(line) {
		return 0, 0, false
	}
	ch := line[index]
	if ch != '`' && ch != '~' {
		return 0, 0, false
	}
	start := index
	for index < len(line) && line[index] == ch {
		index++
	}
	count := index - start
	if count < 3 {
		return 0, 0, false
	}
	if ch == '`' && strings.ContainsRune(line[index:], '`') {
		return 0, 0, false
	}
	return ch, count, true
}

// isClosingFence 判断 line 能否关闭由 opener 字符 / 长度打开的围栏；闭合后只允许空白。
func isClosingFence(line string, ch byte, openerLen int) bool {
	index := 0
	for index < len(line) && index < 4 && line[index] == ' ' {
		index++
	}
	if index > 3 {
		return false
	}
	start := index
	for index < len(line) && line[index] == ch {
		index++
	}
	if index-start < openerLen {
		return false
	}
	return strings.TrimSpace(line[index:]) == ""
}

// isIndentedCodeLine 判断是否为 4 个以上空格 / Tab 开头的缩进代码行。
func isIndentedCodeLine(line string) bool {
	return strings.HasPrefix(line, "\t") || strings.HasPrefix(line, "    ")
}

// splitTableRow 按未转义的 `|` 拆分一行；支持省略首尾竖线。
func splitTableRow(line string) []string {
	value := strings.TrimSpace(line)
	if value == "" {
		return nil
	}
	if strings.HasPrefix(value, "|") {
		value = value[1:]
	}
	if strings.HasSuffix(value, "|") && !escapedPipe(value, len(value)-1) {
		value = value[:len(value)-1]
	}

	cells := make([]string, 0, 4)
	var current strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] == '|' && !escapedPipe(value, i) {
			cells = append(cells, strings.TrimSpace(current.String()))
			current.Reset()
			continue
		}
		current.WriteByte(value[i])
	}
	cells = append(cells, strings.TrimSpace(current.String()))
	return cells
}

// escapedPipe 判断位置 i 的 `|` 前面是否有奇数个反斜杠。
func escapedPipe(value string, index int) bool {
	backslashes := 0
	for i := index - 1; i >= 0 && value[i] == '\\'; i-- {
		backslashes++
	}
	return backslashes%2 == 1
}

func allSeparatorCells(cells []string) bool {
	for _, cell := range cells {
		cell = strings.TrimSpace(cell)
		if cell == "" {
			return false
		}
		if cell[0] == ':' {
			cell = cell[1:]
		}
		if len(cell) > 0 && cell[len(cell)-1] == ':' {
			cell = cell[:len(cell)-1]
		}
		if cell == "" {
			return false
		}
		for _, r := range cell {
			if r != '-' {
				return false
			}
		}
	}
	return true
}

// normalizeCells 去掉单元格首尾空白与 `\|` 的转义差异；不补齐 / 截断列数，
// 因为 Lute 输出可能把代码里的 `\|` 拆成额外单元格，比较时按整行还原。
func normalizeCells(cells []string) []string {
	out := make([]string, len(cells))
	for i, cell := range cells {
		out[i] = strings.TrimSpace(strings.ReplaceAll(cell, `\|`, "|"))
	}
	return out
}

// rowKey 把一行拼回文本：保留单元格之间的 `|`，并丢弃行尾空单元格。
// 这样「`a|b` 被拆成两格 + 末尾空列」与原单元格比较时能还原成同一行。
func rowKey(cells []string) string {
	end := len(cells)
	for end > 0 && cells[end-1] == "" {
		end--
	}
	return strings.Join(cells[:end], "|")
}

func tablesEquivalent(left, right [][]string) bool {
	if len(left) != len(right) {
		return false
	}
	for i := range left {
		if rowKey(left[i]) != rowKey(right[i]) {
			return false
		}
	}
	return true
}

func normalizeNewlines(value string) string {
	value = strings.ReplaceAll(value, "\r\n", "\n")
	return strings.ReplaceAll(value, "\r", "\n")
}
