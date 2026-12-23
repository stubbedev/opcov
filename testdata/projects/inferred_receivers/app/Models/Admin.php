<?php

namespace App\Models;

use Illuminate\Contracts\Auth\Authenticatable;
use Illuminate\Database\Eloquent\Model;

class Admin extends Model implements Authenticatable
{
    public function getAuthIdentifierName()
    {
        return 'id';
    }

    public function rename(string $name): void
    {
    }
}
