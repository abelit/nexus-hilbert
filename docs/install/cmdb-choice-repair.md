# CMDB 枚举值归一化修复

`web/API` 的契约是存储和接口返回枚举值（如 `active`），页面按属性 `choice_value[].option.label`（如“使用中”）渲染。历史批量写入可能把标签写进值表和 `c_cis.props_json`，导致筛选、唯一键和外部集成与枚举值不匹配，编辑时也无法按选项切换。

`nexus-hilbert-cmdb` 提供一个显式维护命令，把明确的“标签值”归一化回配置的 `choice.value`。它不是启动副作用，必须先 plan 再 apply。

## 命令

```bash
# 只输出修复计划，不写入数据
nexus-hilbert-cmdb --plan-choice-repair

# 真实执行（写值表、props_json 和审计记录）
nexus-hilbert-cmdb --apply-choice-repair
```

命令会先执行 `cmdbdata.Migrate`，然后输出 JSON 报告并退出，不启动 HTTP 服务。`--apply-choice-repair --dry-run` 等价于 plan。

## 行为

- 只处理 `is_choice=1` 且为静态选项的来源；Webhook、脚本或其他模型引用的动态枚举跳过。
- 存储值已等于 `choice.value`：不修改。
- 存储值唯一匹配某个 `option.label`：写回对应的 `choice.value`。
- 多个选项标签相同（歧义）或无法匹配任何值/标签：不猜测、不修改，列入 `unmatched` / `ambiguous` 报告。
- 多值属性按整组处理；任一项无法确定时整个属性保持原样。
- 修复通过普通 `UpsertCIValues` 路径写入：软删除旧值行、插入新值行、重新生成 `props_json` 并记录 `origin=repair` 的审计记录。
- 命令幂等：修复完成后再次执行，`cis_changed` 应为 0。

## 输出

```json
{
  "dry_run": true,
  "rows_scanned": 974,
  "cis_changed": 116,
  "values_changed": 974,
  "changes": [
    {
      "ci_id": 3081,
      "type_id": 32,
      "attr_id": 294,
      "attribute": "data_status",
      "old_value": "使用中",
      "new_value": "active",
      "label": "使用中"
    }
  ],
  "unmatched": [],
  "ambiguous": [],
  "failed": []
}
```

## 执行前与回滚

1. 先找到并停止/修正按标签回写的外部同步或批量脚本，否则修复会被再次覆盖。
2. 全量备份 MySQL（至少 `c_cis`、`c_value_*`、`c_records`、`c_attribute_histories`）并保存 plan 报告。
3. 生产执行放在低峰窗口；按 CI 事务提交，失败的 CI 会出现在 `failed` 报告中，命令以非 0 退出。
4. 回滚使用备份恢复或按 plan 报告反向映射；若写入校验已启用，回滚前需同步回滚服务版本，否则旧的标签值会在后续写入时被拒绝。

## 写入约束

修复上线后，实例写入统一校验静态枚举成员：非 `choice.value` 的标签或未知值会被拒绝（HTTP 400）；修改或删除正在被实例使用的枚举 `value` 会被拒绝（HTTP 409）。只改显示标签或新增枚举值不受影响。
