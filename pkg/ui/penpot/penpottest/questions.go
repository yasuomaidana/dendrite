package penpottest

import "fmt"

// Ids inside the scratch design.
const (
	page     = "f7dcf6aa-eeea-81a8-8009-25867ec1bf37"
	button   = "f095ed27-5dcc-46b8-912d-650ba638cdc1" // the variant container
	primary  = "72969042-a33f-4fa6-8812-9d1168198c49" // the board of the variant "primary"
	ghost    = "c949c5c8-3678-4f70-b9bc-0c49d03bbda6"
	checkout = "c5c8660f-4d00-488f-ab9e-c8aa5b3f64bd"
	instance = "1ff84493-baf9-4e99-89d2-ecc55e5b1bcf" // the primary button on the checkout board
	hubPage  = "f7dcf6aa-eeea-81a8-8009-259eab5c8063"
	row      = "9a771902-0ebb-4870-922b-579982df735e"
)

func link(file, page, frame string) string {
	return fmt.Sprintf(`"link":{"file_id":%q,"page_id":%q,"frame_id":%q}`, file, page, frame)
}

func board(frame, rest string) string {
	return "{" + link(Scratch, page, frame) + `,"id":"` + frame + `",` + rest + "}"
}

func at(file, page, frame string) map[string]any {
	return map[string]any{"file_id": file, "page_id": page, "frame_id": frame}
}

const (
	primaryTokens = `"tokens":{"fill":"color.primary","r1":"radius.md","r2":"radius.md","r3":"radius.md","r4":"radius.md"}`
	nested        = `"name":"Button","type":"frame","x":20,"y":20,"width":120,"height":40,"component_id":"74586453-2757-49ab-9dc8-d5349f4a1d30","tokens":{"fill":"color.primary","p1":"space.sm"}`
	rowLayout     = `"layout":{"type":"flex","direction":"row","align":"center","justify":"space-between","row_gap":4,"column_gap":12,"padding":[8,16,8,16]}`
	rowBox        = `"name":"Row","type":"frame","x":100.5,"y":-40,"width":320,"height":64,`
)

// Questions use each of the eight tools. The query of penpot_files keeps every other design out of the answer.
var Questions = []Question{
	{Tool: "penpot_files", Args: map[string]any{"query": "dendrite-scratch-hub"}, Want: `{"total":1,"items":[` +
		`{"id":"` + ScratchHub + `","name":"dendrite-scratch-hub","project":"dendrite-scratch","team":"Default","revision":1}]}`},
	{Tool: "penpot_pages", Args: map[string]any{"file_id": Scratch}, Want: `{"total":1,"items":[{"id":"` + page + `","name":"Page 1"}]}`},
	{Tool: "penpot_tokens", Args: map[string]any{"file_id": Scratch}, Want: `{"total":7,"items":[` +
		`{"name":"color.on-primary","type":"color","value":"{color.white}","resolved":"#FFFFFF","set":"brand"},` +
		// theme/dark defines it too, and is off
		`{"name":"color.primary","type":"color","value":"#3366FF","set":"brand","description":"Main action"},` +
		`{"name":"color.white","type":"color","value":"#FFFFFF","set":"brand"},` +
		`{"name":"font.body","type":"fontFamilies","value":"Inter, Arial","set":"brand"},` +
		`{"name":"font.body2","type":"fontFamilies","value":"Inter, Arial","set":"brand"},` +
		`{"name":"radius.md","type":"borderRadius","value":"8","set":"brand"},` +
		`{"name":"space.sm","type":"spacing","value":"{radius.md} * 2","resolved":"8 * 2","set":"brand"}]}`},
	{Tool: "penpot_tokens", Args: map[string]any{"file_id": ScratchHub, "query": "card"}, Want: `{"total":1,"items":[` +
		`{"name":"shadow.card","type":"shadow","fields":{"blur":"2","color":"#00000033","inset":"false","offsetX":"0","offsetY":"1","spread":"0"},"set":"light"}]}`},
	{Tool: "penpot_tokens", Args: map[string]any{"file_id": ScratchHub, "query": "color.bg"}, Want: `{"total":2,"items":[` +
		`{"name":"color.bg","type":"color","value":"#FFFFFF","set":"light"},{"name":"color.bg","type":"color","value":"#000000","set":"dark"}]}`},
	{Tool: "penpot_tokens_css", Args: map[string]any{"file_id": Scratch}, Want: `:root {
  --color-on-primary: var(--color-white);
  --color-primary: #3366FF;
  --color-white: #FFFFFF;
  --font-body2: Inter, Arial;
  --font-body: Inter, Arial;
  --radius-md: 8px;
  --space-sm: calc(var(--radius-md) * 2);
}
`},
	{Tool: "penpot_components", Args: map[string]any{"file_id": Scratch}, Want: `{"total":1,"items":[{"id":"` + button + `","name":"Button",` +
		link(Scratch, page, button) + `,"props":[{"name":"variant","values":["ghost","primary"]}],"variants":[` +
		`{"id":"103d2a3e-6dca-46a6-a52a-cd6210455615","frame_id":"` + ghost + `","values":{"variant":"ghost"}},` +
		`{"id":"74586453-2757-49ab-9dc8-d5349f4a1d30","frame_id":"` + primary + `","values":{"variant":"primary"}}]}]}`},
	{Tool: "penpot_frames", Args: map[string]any{"file_id": Scratch}, Want: `{"total":5,"items":[` +
		board(button, `"name":"Button","type":"frame","x":100,"y":100,"width":300,"height":200`) + "," +
		board(primary, `"name":"Button","type":"frame","x":20,"y":20,"width":120,"height":40,`+primaryTokens) + "," +
		board(ghost, `"name":"Button","type":"frame","x":20,"y":100,"width":120,"height":40`) + "," +
		board(checkout, `"name":"Checkout","type":"frame","x":600,"y":100,"width":400,"height":300`) + "," +
		board(instance, nested) + `]}`},
	{Tool: "penpot_frames", Args: map[string]any{"file_id": ScratchHub, "page_id": hubPage}, Want: `{"total":1,"items":[{` +
		link(ScratchHub, hubPage, row) + `,"id":"` + row + `",` + rowBox + rowLayout + `}]}`},
	// Alone, a board is placed on the page; in a list or in its parent, relative to that parent.
	{Tool: "penpot_frame", Args: at(Scratch, page, checkout), Want: board(checkout,
		`"name":"Checkout","type":"frame","x":600,"y":100,"width":400,"height":300,"layers":[{"id":"`+instance+`",`+nested+`}]`)},
	{Tool: "penpot_export_svg", Args: at(Scratch, page, checkout), Want: "penpot needs a signed-in session for this", Fails: true},
	{Tool: "penpot_tokens", Args: map[string]any{"file_id": Unknown}, Want: "not found in penpot: file " + Unknown, Fails: true},
	{Tool: "penpot_frames", Args: map[string]any{"file_id": Scratch, "page_id": Unknown}, Want: "not found in penpot: page " + Unknown, Fails: true},
	{Tool: "penpot_frame", Args: at(Scratch, page, Unknown), Want: "not found in penpot: frame " + Unknown, Fails: true},
}
