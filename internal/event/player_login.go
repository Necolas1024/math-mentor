package event

type PlayerLogin struct {
	ActorId         string // actor id
	PlayerID        uint64 // player id
	LoginDays       int    // 累计登录天数(每天+1)
	ContinueDays    int    // 连续登录天数(超过一天则归零)
	MaxContinueDays int    // 最大连续登录天数
}

func NewPlayerLogin(actorID string, playerID uint64) PlayerLogin {
	event := PlayerLogin{
		ActorId:  actorID,
		PlayerID: playerID,
	}
	return event
}

func (PlayerLogin) Name() string {
	return PlayerLoginKey
}

func (p PlayerLogin) UniqueID() int64 {
	return int64(p.PlayerID)
}
