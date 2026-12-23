<?php

namespace Illuminate\Database\Eloquent;

trait BroadcastsEvents
{
    public function broadcastCreated($channels = null)
    {
        return null;
    }

    public function broadcastUpdated($channels = null)
    {
        return null;
    }

    public function broadcastTrashed($channels = null)
    {
        return null;
    }

    public function broadcastRestored($channels = null)
    {
        return null;
    }

    public function broadcastDeleted($channels = null)
    {
        return null;
    }

    public function broadcastOn($event)
    {
        return [$this];
    }

    public function broadcastConnection()
    {
    }

    public function broadcastQueue()
    {
    }

    public function broadcastAfterCommit()
    {
        return false;
    }
}
