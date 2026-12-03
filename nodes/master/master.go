// Package master 集群主控制节点，负责节点注册、心跳检测、集群服务发现
package master

import (
	"github.com/cherry-game/cherry"
)

func Run(profileFilePath, nodeID string) {
	app := cherry.Configure(profileFilePath, nodeID, false, cherry.Cluster)
	app.Startup()
}
