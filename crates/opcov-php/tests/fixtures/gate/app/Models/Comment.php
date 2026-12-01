<?php

namespace App\Models;

use App\Policies\CommentRules;
use Illuminate\Database\Eloquent\Attributes\UsePolicy;
use Illuminate\Database\Eloquent\Model;

#[UsePolicy(CommentRules::class)]
class Comment extends Model
{
}
