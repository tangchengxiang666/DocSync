import { Controller, Head, Options, Get, Post, HttpCode, HttpStatus } from '@nestjs/common';
@Controller('audit')
export class Demo {
  @Head('info')
  head() {}

  @Options('info')
  options() { return {}; }

  @Post('accepted')
  @HttpCode(HttpStatus.ACCEPTED)
  submit() { return {}; }

  @Get('end')
  end() { return {}; }
}
