# 项目关闭后下一账期重分摊演算留档

场景：成本池 pool-demo，账期 2026-11，总额 10001 分；项目 proj-a、proj-b、proj-c 当期计量用量分别为 1、1、2。proj-b 月中关停，登记 CloseProject("proj-b", "2026-12")。

## 2026-11（关闭当月，proj-b 仍按整月权重参与）

- 权重合计 = 1 + 1 + 2 = 4
- 向下取整：proj-a = 10001*1/4 = 2500，proj-b = 2500，proj-c = 10001*2/4 = 5000
- 分币差 = 10001 - 10000 = 1，并入权重最大的 proj-c，得 5001
- 调整行：ROUNDING_ADJUSTMENT = 1（仅审计记录，不计入项目合计）
- 项目份额合计 = 2500 + 2500 + 5001 = 10001，守恒

## 2026-12（关闭次月，proj-b 不参与，份额按剩余项目权重重分摊）

- 参与项目：proj-a（权重 1）、proj-c（权重 2），权重合计 = 3
- 向下取整：proj-a = 10001*1/3 = 3333，proj-c = 10001*2/3 = 6667
- 分币差 = 10001 - 10000 = 1，并入权重最大的 proj-c，得 6668
- 调整行：ROUNDING_ADJUSTMENT = 1
- 项目份额合计 = 3333 + 6668 = 10001，守恒
- 2026-11 已分摊的份额记录（含 proj-b 的 2500）不回改、不删除

## 实际运行输出（演算程序实跑，与手工推导一致）

```
2026-11 allocate:
  proj-a               weight=1 amount=2500 adj=false
  proj-b               weight=1 amount=2500 adj=false
  proj-c               weight=2 amount=5001 adj=false
  ROUNDING_ADJUSTMENT  weight=0 amount=1 adj=true
2026-12 reallocate (proj-b closed):
  proj-a               weight=1 amount=3333 adj=false
  proj-c               weight=2 amount=6668 adj=false
  ROUNDING_ADJUSTMENT  weight=0 amount=1 adj=true
november shares after close (unchanged):
  proj-a               weight=1 amount=2500 adj=false
  proj-b               weight=1 amount=2500 adj=false
  proj-c               weight=2 amount=5001 adj=false
  ROUNDING_ADJUSTMENT  weight=0 amount=1 adj=true
```
