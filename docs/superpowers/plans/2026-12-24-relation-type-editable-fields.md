# 关系类型镜像字段可编辑实施计划

1. 模型层：更新 `RelationType` 注释，新增 `semantic_edited` 列。
2. 迁移层：启动回填跳过 `semantic_edited = true` 的行；补测试。
3. 业务层：引入可选字段输入 `Fields`，实现创建/局部更新与校验；补测试。
4. 存储层：`Update` 写入全部可编辑列；补测试。
5. HTTP 层：请求体使用指针字段兼容缺省语义，放宽请求体上限；补测试。
6. 前端 API 类型与关系类型表单补齐全部字段；更新测试。
7. 运行 `go test -race` 受影响包、前端测试/build/lint、`git diff --check`。
