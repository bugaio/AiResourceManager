# Preset 资源复用

Preset 将一组资源组织成可共同管理和部署的配置集合。本词表定义本次跨 Preset 私有资源复用的领域用语。

## Language

**Preset**：
可统一管理、组合和部署的一组资源。
_Avoid_：资源分组（资源分组是另一项已有功能）

**全局资源**：
不专属于某个 Preset、可被多个 Preset 关联使用的资源。
_Avoid_：公共私有资源

**私有资源**：
专属于一个 Preset、由该 Preset 独立管理的资源。
_Avoid_：跨 Preset 共享资源

**关联**：
将已有全局资源纳入 Preset 使用，仍使用同一个资源。
_Avoid_：复制

**复制**：
以已有资源的内容创建独立的新资源，之后双方的编辑与删除互不影响。
_Avoid_：引用、关联、同步

**来源 Preset**：
提供待复制私有资源的 Preset。
_Avoid_：父 Preset

**目标 Preset**：
接收复制所得私有资源的当前 Preset。
_Avoid_：子 Preset

**待添加资源**：
已在添加面板中选定、尚未最终保存到目标 Preset 的资源。
_Avoid_：已创建资源

**Skill**：
以技能说明及其配套文件构成的资源。
_Avoid_：仅技能名称

**MdConfig**：
以 Markdown 内容表达配置或指令的资源。
_Avoid_：Agent（旧称）

**Config**：
以配置片段表达设置、在部署时参与配置合并的资源。
_Avoid_：Preset（Preset 组织资源，而非单个配置片段）

**Prompt**：
可独立管理与部署的提示词内容资源。
_Avoid_：私有 Skill
