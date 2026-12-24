# 关系类型镜像字段可编辑设计

## 目标

CMDB 关系类型的新增和编辑支持全部镜像字段：`category`、`direction`、`propagates_default`、`weight_default`、`inverse_of`、`transitive`、`sub_property_of`、`display_name_zh`、`display_name_en`、`description`、`deprecated`、`replacement`、`revision`、`display_name_override`。这些字段以 CMDB 为权威持久化，不再依赖 topocortex 同步写入。

## 方案（已确认：方案 A）

- 扩展现有 `POST /v1/cmdb/relation-types` 与 `PUT /v1/cmdb/relation-types/{id}` 请求体，新增字段全部可选。
- `PUT` 缺省字段保持原值；显式传入零值（`""`、`false`、`0`、`[]`）会写入。只传 `{name, color}` 的旧调用方行为不变。
- `POST` 缺省字段使用现有默认值；`name` 仍必填，`color` 为空仍回落到默认色。
- 新增 `semantic_edited` 标记：经 CMDB 创建或编辑过的行置为 true，启动时的语义/反向关系回填跳过这些行，避免管理员清空字段后又被回填覆盖。
- 校验：`direction` 仅允许空值或 `src_to_dst` / `dst_to_src` / `bidirectional`；`weight_default` 为 0–1 的有限数；`revision >= 0`；字符串字段按列宽限制 rune 长度；`sub_property_of` 限制 32 项、每项 1–64 字符；请求体上限放宽到 64 KiB 以容纳说明文本。

## 前端

关系类型表单（Modal `lg`）按基本信息、语义与传播、显示与说明、状态分区，编辑全部字段；`sub_property_of` 用逗号分隔输入；提交时显式发送全部字段，以便清空和置零。列表页展示不变。

## 验证

- Go：`relationtype` 业务、HTTP、store 测试，`citype/store` 迁移回填测试，`go test -race` 受影响包。
- 前端：`RelationTypes.test.tsx`、`npm run build`、`npm run lint`。
- 视觉：尽量检查 light/dark 截图；无法运行时如实说明。
