<?php

namespace App\Models;

use Illuminate\Database\Eloquent\BroadcastsEvents;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Database\Eloquent\SoftDeletes;

class Track extends Model
{
    use BroadcastsEvents;
    use SoftDeletes;

    public function broadcastAs($event)
    {
        return 'track';
    }

    public function broadcastTrashed($channels = null)
    {
        return null;
    }
}
