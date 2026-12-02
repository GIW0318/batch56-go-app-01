# 分级波次的批量处置与中止

## 题面

内容治理的批量处置页在季度巡检时被翻开：一批对象按风险分成三档，操作员先点了高风险波次，系统没要二次确认就执行了；中途发现名单有误点了中止，已经执行的低风险波次被一起回滚，处置记录全没了；同一个对象被两位审核员各提交一次，处置结果叠成了两条。巡检还顺手核了另一个批次，确认按钮点过两次，两次都记成已确认，波次却只跑了一半。问题落在模块 gsb/batch56-go-app-moderation-05 的 moderation_wave_batch.go，核心类型 ModerationWaveBatch，需要把波次顺序、二次确认、中止语义与对象幂等补齐。

对外入口（非法输入返回对应错误码）：

func NewModerationWaveBatch() *ModerationWaveBatch
func (b *ModerationWaveBatch) CreateBatch(batchID string, items []Item) error
func (b *ModerationWaveBatch) FreezeMembers(at int64) error
func (b *ModerationWaveBatch) OfferItem(key string, risk int, action string) error
func (b *ModerationWaveBatch) RunWave(wave int) error
func (b *ModerationWaveBatch) ConfirmWave(wave int) error
func (b *ModerationWaveBatch) AbortBatch(reason string) error
func (b *ModerationWaveBatch) RollbackWave(wave int) error
func (b *ModerationWaveBatch) ApplyItem(key, action string) error

辅助读取入口为 BatchState、Waves、Results、NextBatchKeys、MemberCount、WaveState、Snapshot、Restore，批次状态取值为 created、frozen、running、aborted。

需要补齐的行为：

1. 建批时校验批次标识、成员清单与风险等级，空标识、空成员、重复对象键或风险等级不在一至三之间返回 ErrInvalidBatch。
2. 波次按风险等级固定升序，不能跳波：低风险波次未执行前，调用高风险波次返回 ErrWaveOrder。
3. 批次成员在冻结时固定，冻结之后新到的对象只进入下一批清单，不扩充当前批的成员数。
4. 低风险波次直接执行，执行后波次为 executed，批次进入 running；每个成员生成一条处置结果，结果按成员加入顺序追加。
5. 高风险波次（风险等级三）执行前必须二次确认，未确认调用返回 ErrWaveNotConfirmed，且不产生任何结果。
6. 二次确认只对最高风险波次有效，对其他波次调用返回 ErrInvalidBatch。
7. 低风险波次可以单独回退，回退后该波次的处置结果被移除、波次为 rolledback；高风险波次回退返回 ErrWaveOrder。
8. 中止只阻止未执行波次，已执行波次的结果保留并登记为已生效；中止后再调用任何波次返回 ErrBatchAborted。
9. 每个对象带幂等项键，重复提交同一对象只更新结果的动作，不新增第二条处置结果；结果记录对象键、所属波次与动作，所属波次取对象的风险等级。
10. 低风险波次回退后，同一对象是否允许进入后续高风险波次按对象键与波次归属判断，不重复生成同键结果。
11. 二次确认与波次开始落在同一时刻时，以先提交的那一步状态为准，后一步不再重新判定。
12. 中止后未执行波次的对象是否自动转入下一批按批次状态判断，不改变已冻结成员清单。

硬约束：波次顺序按风险等级固定，不可跳波；高风险波次执行前必须二次确认；中止只阻止未执行波次，已执行波次不回滚；批次成员在启动时冻结，新对象进入下一批；波次推进与中止在同一临界区完成，快照恢复后成员、波次状态与结果必须一致，重复提交与重复恢复都要幂等。

交付 moderation_wave_batch.go 的实现、一份说明波次顺序与中止边界如何复核的记录，以及本机跑通的测试输出。复核记录按波次列出成员、确认时刻、执行结果与中止前后的状态，原有测试保持原样，只用标准库，改动留在本仓库。

## 模块与包

- 模块路径：gsb/batch56-go-app-moderation-05
- 包名：task
- 实现文件：moderation_wave_batch.go
- 测试目录：tests

## 运行方式

```bash
go test ./...
```
