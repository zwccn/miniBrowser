// P4 外链脚本演示：按文档顺序在页面加载后执行。
var status = document.getElementById('status');
status.textContent = '外链脚本已加载，等待定时器...';
setTimeout(function () {
  status.textContent = '定时器已触发 (100ms)';
}, 100);
