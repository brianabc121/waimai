# 常用备注样板代码

效果图 [note-memory-screens/](../note-memory-screens/) 用的样板，假数据，不是正式实现。

```bash
git apply docs/mockups/note-memory-prototype/prototype.patch
cd web && npx vite --port 5173
```

- `web/src/proto/noteMemoryMock.ts`：示意句子（店员小陈、顾客各一份）
- `web/src/proto/NoteMemoryChips.vue`：“常用 / 我常写的”一行（自己写过的实线，店里常写的虚线，点一下填进框里、再点拿掉）
- `web/src/proto/NoteMemoryManage.vue`：“我的常用备注”管理框
- 改了 `DineOrder.vue`、`dine.css`、`ManualOrderView.vue`、`ChoiceSheet.vue`、`CheckoutView.vue` 把上面两个放进去

看完 `git checkout -- web && rm -rf web/src/proto` 还原。
