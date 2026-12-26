import {Get,Post,Controller,Query,Body,UseInterceptors,UploadedFile,UploadedFiles} from '@nestjs/common';
import { FileInterceptor, FilesInterceptor } from '@nestjs/platform-express';
@Controller('n')
export class NController {
 @Get('a')
 a(@Query('page') page = 1, @Query('sort') sort: string = 'asc') {return {page,sort};}
 @Post('upload')
 @UseInterceptors(FileInterceptor('file'))
 upload(@UploadedFile() file: Express.Multer.File, @Body('title') title: string) {return {title};}
 @Post('uploads')
 @UseInterceptors(FilesInterceptor('files'))
 uploads(@UploadedFiles() files: Express.Multer.File[]) {return {};}
}
