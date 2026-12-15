package springboot

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCommentsAndSwaggerAnnotationsExtracted(t *testing.T) {
	dir := t.TempDir()
	dto := `package com.demo;
import io.swagger.annotations.ApiModelProperty;
import io.swagger.v3.oas.annotations.media.Schema;

public class CommentReq {
    /**
     * 评论主键 ID
     * @since 1.0
     */
    private Long commentId;

    // 评论正文内容
    private String content;

    private Integer floor; // 楼层号

    @ApiModelProperty("点赞数")
    private Integer likeCount;

    @Schema(description = "纬度坐标")
    private Double latitude;
}
`
	ctrl := `package com.demo;
import io.swagger.annotations.ApiOperation;
import org.springframework.web.bind.annotation.*;

@RestController
@RequestMapping("/social/comment")
public class CommentController {
    /**
     * 新增评论接口
     */
    @PostMapping("/add-comment")
    public CommentReq add(@RequestBody CommentReq req) {
        return req;
    }

    @ApiOperation("删除评论")
    @DeleteMapping("/{id}")
    public void remove(@PathVariable("id") Long id) {}
}
`
	if err := os.WriteFile(filepath.Join(dir, "CommentReq.java"), []byte(dto), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "CommentController.java"), []byte(ctrl), 0o644); err != nil {
		t.Fatal(err)
	}

	c, err := New().Parse(dir)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(c.Endpoints) != 2 {
		t.Fatalf("expected 2 endpoints, got %d", len(c.Endpoints))
	}

	for _, ep := range c.Endpoints {
		if ep.Method == "POST" {
			if ep.Summary != "新增评论接口" {
				t.Fatalf("expected JavaDoc summary '新增评论接口', got %q", ep.Summary)
			}
			props := ep.RequestBody.Properties
			want := map[string]string{
				"commentId": "评论主键 ID",
				"content":   "评论正文内容",
				"floor":     "楼层号",
				"likeCount": "点赞数",
				"latitude":  "纬度坐标",
			}
			for k, w := range want {
				if props[k] == nil || props[k].Description != w {
					t.Errorf("field %s description: want %q, got %+v", k, w, props[k])
				}
			}
		}
		if ep.Method == "DELETE" && ep.Summary != "删除评论" {
			t.Fatalf("expected @ApiOperation summary '删除评论', got %q", ep.Summary)
		}
	}
}
