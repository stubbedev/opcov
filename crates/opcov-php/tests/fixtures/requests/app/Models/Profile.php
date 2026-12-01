<?php

namespace App\Models;

use App\Http\Resources\ProfileResource;
use Illuminate\Database\Eloquent\Attributes\UseResource;
use Illuminate\Database\Eloquent\Model;

#[UseResource(ProfileResource::class)]
class Profile extends Model
{
}
