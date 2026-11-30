@for($i = 0; $i < 10; $i++)
    {{ $i }}
    @continue($i === 2)
    @break($i > 5)
@endfor
@foreach($users as $user)
    {{ $user->name }}
    @continue
    @break(2)
@endforeach
@foreach ($order->lines() as $index => $line)
    {{ $index }}: {{ $line->total() }}
@endforeach
@forelse($posts as $post)
    {{ $post->title }}
@empty
    no posts
@endforelse
@while($queue->next())
    work
    @break
@endwhile
@foreach($groups as $group)
    @forelse($group->items as $item)
        {{ $item }}
    @empty
        empty
    @endforelse
@endforeach
@continue(0)
@break(-3)
