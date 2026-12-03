package center

import (
	"github.com/Necolas1024/math-mentor/internal/data"
	"github.com/Necolas1024/math-mentor/nodes/center/db"
	"github.com/Necolas1024/math-mentor/nodes/center/module/account"
	"github.com/Necolas1024/math-mentor/nodes/center/module/ops"
	"github.com/Necolas1024/math-mentor/nodes/center/module/rank"
	"github.com/cherry-game/cherry"
	cherryCron "github.com/cherry-game/components/cron"
)

func Run(profileFilePath, nodeID string) {
	app := cherry.Configure(
		profileFilePath,
		nodeID,
		false,
		cherry.Cluster,
	)

	app.Register(cherryCron.New())
	app.Register(data.New())
	app.Register(db.New())

	app.AddActors(
		&account.ActorAccount{},
		&ops.ActorOps{},
		&rank.ActorRank{},
	)

	app.Startup()
}
