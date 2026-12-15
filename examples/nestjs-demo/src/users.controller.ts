export class CreateTaskDto {
  title: string;
  priority: string; // Breaking: doc says number
  note?: string;
}

export interface TaskVo {
  id: number;
  title: string;
  assignee?: string; // Warning: missing in doc
}

@Controller('api/v1/tasks')
export class TasksController {
  @Get(':id')
  async findOne(@Param('id') id: string): Promise<TaskVo> {
    return {} as TaskVo;
  }

  @Post()
  async create(@Body() dto: CreateTaskDto): Promise<TaskVo> {
    return {} as TaskVo;
  }

  @Post('export')
  async exportTasks(@Query('status') status?: string): Promise<TaskVo[]> {
    return [];
  }
}
