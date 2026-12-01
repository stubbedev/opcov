<?php

namespace App\Models;

use Illuminate\Contracts\Translation\HasLocalePreference;
use Illuminate\Database\Eloquent\Model;
use Illuminate\Notifications\Notifiable;

class User extends Model implements HasLocalePreference
{
    use Notifiable;

    protected function routeNotificationForSlack($notification)
    {
        return '';
    }

    public function routeNotificationForMail($notification)
    {
        return '';
    }

    public function preferredLocale()
    {
        return 'en';
    }

    public function receivesBroadcastNotificationsOn($notification)
    {
        return '';
    }
}
