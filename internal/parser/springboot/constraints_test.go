package springboot

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEnumConstraintsAliasesAndMultipart(t *testing.T) {
	dir := t.TempDir()
	enumFile := filepath.Join(dir, "OrderStatus.java")
	dtoFile := filepath.Join(dir, "CreateOrderReq.java")
	ctrlFile := filepath.Join(dir, "OrderController.java")

	_ = os.WriteFile(enumFile, []byte(`
package demo;
public enum OrderStatus {
    PENDING(1),
    PAID(2),
    CANCELLED(3);
    private final int code;
    OrderStatus(int code) { this.code = code; }
}
`), 0o644)

	_ = os.WriteFile(dtoFile, []byte(`
package demo;
public class CreateOrderReq {
    @NotBlank
    @Size(min = 2, max = 32)
    @Pattern(regexp = "^[A-Za-z0-9_]+$")
    @Schema(description = "订单号", example = "ORD2026001")
    @JsonProperty("order_no")
    private String orderNo;

    @Min(1)
    @Max(999)
    @JSONField(name = "item_count")
    private Integer itemCount;

    @Schema(description = "订单状态")
    private OrderStatus status;
}
`), 0o644)

	_ = os.WriteFile(ctrlFile, []byte(`
package demo;
@RestController
@RequestMapping("/orders")
public class OrderController {
    @PostMapping
    public void create(@RequestBody CreateOrderReq req) {}

    @PostMapping("/upload")
    public void upload(@RequestPart("file") MultipartFile file, @RequestPart("remark") String remark) {}
}
`), 0o644)

	p := New()
	c, err := p.Parse(dir)
	if err != nil {
		t.Fatalf("Parse failed: %v", err)
	}
	if len(c.Endpoints) != 2 {
		t.Fatalf("expected 2 endpoints, got %d", len(c.Endpoints))
	}

	for _, ep := range c.Endpoints {
		switch ep.Path {
		case "/orders":
			if ep.RequestBody == nil {
				t.Fatal("expected requestBody for /orders")
			}
			orderNo := ep.RequestBody.Properties["order_no"]
			if orderNo == nil {
				t.Fatalf("expected aliased field order_no, got %+v", ep.RequestBody.Properties)
			}
			if orderNo.Example != "ORD2026001" {
				t.Errorf("expected example ORD2026001, got %q", orderNo.Example)
			}
			if orderNo.MinLength == nil || *orderNo.MinLength != 2 || orderNo.MaxLength == nil || *orderNo.MaxLength != 32 {
				t.Errorf("expected minLength=2 maxLength=32, got %v %v", orderNo.MinLength, orderNo.MaxLength)
			}
			if orderNo.Pattern != "^[A-Za-z0-9_]+$" {
				t.Errorf("expected pattern, got %q", orderNo.Pattern)
			}
			itemCount := ep.RequestBody.Properties["item_count"]
			if itemCount == nil || itemCount.Minimum == nil || *itemCount.Minimum != 1 || itemCount.Maximum == nil || *itemCount.Maximum != 999 {
				t.Errorf("expected item_count min=1 max=999, got %+v", itemCount)
			}
			status := ep.RequestBody.Properties["status"]
			if status == nil || len(status.Enum) != 3 || status.Enum[0] != "PENDING" || status.Enum[2] != "CANCELLED" {
				t.Errorf("expected enum [PENDING PAID CANCELLED], got %+v", status)
			}
		case "/orders/upload":
			if ep.RequestContentType != "multipart/form-data" {
				t.Errorf("expected multipart/form-data, got %q", ep.RequestContentType)
			}
			if ep.RequestBody == nil || ep.RequestBody.Properties["file"] == nil || ep.RequestBody.Properties["file"].Format != "binary" {
				t.Errorf("expected binary file property, got %+v", ep.RequestBody)
			}
			if ep.RequestBody.Properties["remark"] == nil || ep.RequestBody.Properties["remark"].Type != "string" {
				t.Errorf("expected string remark property, got %+v", ep.RequestBody)
			}
		}
	}
}
