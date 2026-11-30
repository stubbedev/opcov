<?php

namespace App\Models;

use App\Values\Status;
use Illuminate\Database\Eloquent\Model;

/**
 * @property \App\Values\Headline $note
 */
class Comment extends Model
{
    protected static string $builder = CommentBuilder::class;

    protected static string $collectionClass = CommentCollection::class;

    protected $casts = [
        'note' => Status::class,
    ];
}
