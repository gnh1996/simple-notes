package localfile

import (
	"os"
	"strings"
	"testing"
)

const compactTable = `intro

|a|bb|
|-|-|
|1|2|
|333|4|

outro`

const formattedTable = `intro

| a   | bb |
| --- | -- |
| 1   | 2  |
| 333 | 4  |

outro`

func TestPreserveUnchangedTables(t *testing.T) {
	if got := preserveUnchangedTables(compactTable, formattedTable); got != compactTable {
		t.Fatalf("未改动的表格应保留原文，got:\n%s", got)
	}
}

func TestPreserveUnchangedTablesKeepsEditedTable(t *testing.T) {
	edited := strings.Replace(formattedTable, "| 1   | 2  |", "| 1Z  | 2  |", 1)
	if got := preserveUnchangedTables(compactTable, edited); got != edited {
		t.Fatalf("改过单元格的表格应保留编辑器输出，got:\n%s", got)
	}
}

func TestPreserveUnchangedTablesMatchesByContent(t *testing.T) {
	original := compactTable + "\n\n|x|yy|\n|---|---|\n| 1 | 2 |"
	// 第一张表改了一个单元格，第二张表只是被 Lute 重排。
	next := `intro

| a | bb |
| - | -- |
| 1 | 2Z |
| 333 | 4 |

outro


| x | yy |
| - | -- |
| 1 | 2 |
`
	want := `intro

| a | bb |
| - | -- |
| 1 | 2Z |
| 333 | 4 |

outro


|x|yy|
|---|---|
| 1 | 2 |
`
	if got := preserveUnchangedTables(original, next); got != want {
		t.Fatalf("只应保留未改动的第二张表，got:\n%s", got)
	}
}

func TestPreserveUnchangedTablesRestoresEscapedPipes(t *testing.T) {
	original := "| code | x |\n| --- | --- |\n| `a\\|b` | 1 |\n"
	next := "| code | x   |\n| ---- | --- |\n| `a|b` | 1   |\n"
	if got := preserveUnchangedTables(original, next); got != original {
		t.Fatalf("转义差异不应视为内容修改，got:\n%s", got)
	}
}

func TestPreserveUnchangedTablesHandlesCRLF(t *testing.T) {
	original := strings.ReplaceAll(compactTable, "\n", "\r\n")
	if got := preserveUnchangedTables(original, formattedTable); got != compactTable {
		t.Fatalf("CRLF 原文应恢复为 LF 表格，got:\n%q", got)
	}
}

func TestPreserveUnchangedTablesSkipsCodeBlocks(t *testing.T) {
	original := "intro\n\n```md\n| a | b |\n|---|---|\n| 1 | 2 |\n```\n\n~~~md\n|x|y|\n|-|-|\n|1|2|\n~~~\n\n    | p | q |\n    |---|---|\n    | 1 | 2 |\n\noutro"
	// 用户只在代码块示例里改了分隔行 / 对齐，不能被当成真实表格还原掉。
	next := strings.Replace(original, "|---|---|", "|:--|--:|", 1)
	next = strings.Replace(next, "|-|-|\n|1|2|", "|:-|-:|\n|1|2|", 1)
	next = strings.Replace(next, "    |---|---|", "    |:--|--:|", 1)
	if got := preserveUnchangedTables(original, next); got != next {
		t.Fatalf("代码块内的示例编辑应保留，got:\n%s", got)
	}
}

func TestPreserveUnchangedTablesIgnoresSetextHeading(t *testing.T) {
	original := "Title\n---\nline | pipe"
	next := "Title\n----\nline | pipe"
	if got := preserveUnchangedTables(original, next); got != next {
		t.Fatalf("Setext 标题不是表格，不应被还原，got:\n%s", got)
	}
}

func TestPreserveUnchangedTablesLeavesNewTable(t *testing.T) {
	original := "intro"
	next := "intro\n\n|a|b|\n|-|-|\n|1|2|\n"
	if got := preserveUnchangedTables(original, next); got != next {
		t.Fatalf("没有原文表格时不应改动，got:\n%s", got)
	}
}

func TestSaveRestoresUnchangedTableFormatting(t *testing.T) {
	path := writeTempFile(t, "table.md", []byte(compactTable+"\n"))
	data, err := readFileData(path)
	if err != nil {
		t.Fatal(err)
	}
	svc := openTestService(t)

	// 模拟在表格外的段落里加一个字，同时 Vditor 把整篇表格重排。
	next := strings.Replace(formattedTable, "intro", "introQ", 1)
	result, err := svc.Save(SaveFileInput{Path: path, Content: next, ExpectedHash: data.Hash})
	if err != nil {
		t.Fatal(err)
	}
	if result.State != "saved" {
		t.Fatalf("state = %q", result.State)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), "|a|bb|") || strings.Contains(string(saved), "| a   | bb |") {
		t.Fatalf("未改动表格应保留原文，got:\n%s", saved)
	}
	if !strings.Contains(string(saved), "introQ") {
		t.Fatalf("段落修改应保留，got:\n%s", saved)
	}
}

func TestSaveForceKeepsFormattedTables(t *testing.T) {
	path := writeTempFile(t, "table.md", []byte(compactTable+"\n"))
	data, err := readFileData(path)
	if err != nil {
		t.Fatal(err)
	}
	svc := openTestService(t)

	// force = 用户确认覆盖：按编辑器内容写，不做表格还原。
	result, err := svc.Save(SaveFileInput{
		Path:         path,
		Content:      formattedTable + "\n",
		ExpectedHash: data.Hash,
		Force:        true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.State != "saved" {
		t.Fatalf("state = %q", result.State)
	}
	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(saved), "| a   | bb |") {
		t.Fatalf("force 保存应保留编辑器输出，got:\n%s", saved)
	}
}
