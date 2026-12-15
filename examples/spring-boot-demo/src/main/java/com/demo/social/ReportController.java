package com.demo.social;

import org.springframework.web.bind.annotation.*;

@RestController
@RequestMapping("/social/report")
public class ReportController {

    @PostMapping("/page")
    public Result<PageVO<ReportPageVO>> page(@RequestBody PageQueryDTO query) {
        return Result.ok(new PageVO<>());
    }

    @PostMapping("/export")
    public void export(@RequestBody PageQueryDTO query) {
    }

    @GetMapping("/{id}")
    public Result<ReportVO> getById(@PathVariable Long id) {
        return Result.ok(new ReportVO());
    }
}